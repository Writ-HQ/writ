// Package webhooks tells other tools what happens in a workspace
// (decision 0057). Owners and admins add endpoints and choose their
// events; modules publish events through package events inside the
// transaction of the change; each event becomes a delivery per endpoint
// that wants it, sent by a River job, signed as the Standard Webhooks
// specification describes, and tried again for about a day.
//
// A delivery carries ids only, unless its endpoint asks for personal
// data: then a person event also carries the person, read when it is sent.
// Endpoints' signing secrets are sealed with WEBHOOK_SECRET_KEY.
package webhooks

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/webhooks/webhooksdb"
)

const (
	// MaxEndpoints is how many endpoints a workspace may have.
	MaxEndpoints = 10
	// MaxURLLength is the longest address.
	MaxURLLength = 2000
	// MaxDescriptionRunes is the longest description.
	MaxDescriptionRunes = 200
	// DefaultPageSize is a page when none is asked for.
	DefaultPageSize = 50
	// MaxPageSize is the largest page.
	MaxPageSize = 100
	// DeliveriesKept is how long deliveries are listed and kept.
	DeliveriesKept = 30 * 24 * time.Hour
	// TestEvent is the type of a test delivery. Endpoints cannot choose it.
	TestEvent = "webhook.test"
)

var (
	// ErrNotFound means no such endpoint in the tenant.
	ErrNotFound = errors.New("webhooks: not found")
	// ErrForbidden means the caller's role may not manage endpoints.
	ErrForbidden = errors.New("webhooks: not allowed")
	// ErrTooMany means the tenant has MaxEndpoints endpoints.
	ErrTooMany = errors.New("webhooks: too many endpoints")
	// ErrInvalidCursor means a cursor that names nothing of the tenant.
	ErrInvalidCursor = errors.New("webhooks: invalid cursor")
	// ErrNotConfigured means this server has no WEBHOOK_SECRET_KEY.
	ErrNotConfigured = errors.New("webhooks: WEBHOOK_SECRET_KEY is not set")
)

// InvalidError is a field the request got wrong.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "webhooks: " + e.Message }

// Teammate is a member as an endpoint shows them.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Endpoint is an endpoint as it is listed; never with its secret.
type Endpoint struct {
	ID                  uuid.UUID
	URL                 string
	Description         string
	Events              []events.Type
	IncludePersonalData bool
	Paused              bool
	CreatedBy           *Teammate
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Created is an endpoint just made, with its secret.
type Created struct {
	Endpoint
	Secret string
}

// New is what an endpoint is made from.
type New struct {
	URL                 string
	Description         string
	Events              []events.Type
	IncludePersonalData bool
}

// Change is what changes on an endpoint; nil leaves a field as it is.
type Change struct {
	URL                 *string
	Description         *string
	Events              []events.Type
	IncludePersonalData *bool
	Paused              *bool
}

// Delivery is one event sent, or being sent, to one endpoint.
type Delivery struct {
	ID             uuid.UUID
	EventType      string
	Status         string
	Attempts       int
	ResponseStatus *int
	Error          *string
	CreatedAt      time.Time
	LastAttemptAt  *time.Time
	DeliveredAt    *time.Time
}

// DB is the application pool.
type DB interface {
	database.Beginner
}

// Service manages endpoints and publishes events to them.
type Service struct {
	db           DB
	inserter     jobs.Inserter
	sealer       *Sealer
	allowPrivate bool
}

// NewService returns a Service. sealer may be nil: then endpoints cannot
// be added or given a new secret (ErrNotConfigured). allowPrivate accepts
// http and addresses on private networks, for local development only.
func NewService(db DB, inserter jobs.Inserter, sealer *Sealer, allowPrivate bool) *Service {
	return &Service{db: db, inserter: inserter, sealer: sealer, allowPrivate: allowPrivate}
}

// Publish records an event for every live, unpaused endpoint of the
// transaction's tenant that wants it, and queues each delivery. It runs
// inside the change's own transaction (events.Publisher).
func (s *Service) Publish(ctx context.Context, tx pgx.Tx, e events.Event) error {
	if !e.Type.Valid() {
		return fmt.Errorf("webhooks: unknown event %q", e.Type)
	}
	q := webhooksdb.New(tx)
	ids, err := q.SubscribedEndpoints(ctx, string(e.Type))
	if err != nil || len(ids) == 0 {
		return wrap("finding endpoints", err)
	}
	data, err := json.Marshal(e.Data)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.queue(ctx, tx, q, id, string(e.Type), data, e.OccurredAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) queue(ctx context.Context, tx pgx.Tx, q *webhooksdb.Queries, endpointID uuid.UUID, eventType string, data []byte, at time.Time) (err error) {
	row, err := q.CreateDelivery(ctx, webhooksdb.CreateDeliveryParams{EndpointID: endpointID, EventType: eventType, Data: data, OccurredAt: at.UTC()})
	if err != nil {
		return wrap("recording a delivery", err)
	}
	if _, err := s.inserter.InsertTx(ctx, tx, DeliverArgs{TenantID: row.TenantID, DeliveryID: row.ID}, nil); err != nil {
		return wrap("queueing a delivery", err)
	}
	return nil
}

// Create adds an endpoint and returns it with its secret.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, in New) (Created, error) {
	if !m.Role.Can(tenants.WebhookManage) {
		return Created{}, ErrForbidden
	}
	if s.sealer == nil {
		return Created{}, ErrNotConfigured
	}
	url, err := ValidURL(in.URL, s.allowPrivate)
	if err != nil {
		return Created{}, err
	}
	description, err := validDescription(in.Description)
	if err != nil {
		return Created{}, err
	}
	types, err := validEvents(in.Events)
	if err != nil {
		return Created{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Created{}, err
	}
	secret, err := NewSecret()
	if err != nil {
		return Created{}, err
	}
	sealed, err := s.sealer.Seal(secret, m.Tenant.ID, id)
	if err != nil {
		return Created{}, err
	}
	var out Created
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		if err := q.LockEndpoints(ctx); err != nil {
			return err
		}
		n, err := q.CountLiveEndpoints(ctx)
		if err != nil {
			return err
		}
		if n >= MaxEndpoints {
			return ErrTooMany
		}
		row, err := q.CreateEndpoint(ctx, webhooksdb.CreateEndpointParams{
			ID: id, Url: url, Description: description, Events: types, IncludePersonalData: in.IncludePersonalData,
			SecretSealed: sealed, CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "webhook.created", EntityType: "webhook", EntityID: id,
			Metadata: map[string]any{"events": types, "include_personal_data": in.IncludePersonalData},
		}); err != nil {
			return err
		}
		loaded, err := load(ctx, tx, []webhooksdb.WebhookEndpoint{row})
		if err != nil {
			return err
		}
		out = Created{Endpoint: loaded[0], Secret: secret}
		return nil
	})
	if err != nil {
		return Created{}, wrap("adding an endpoint", err)
	}
	return out, nil
}

// Get returns one live endpoint.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Endpoint, error) {
	if !m.Role.Can(tenants.WebhookManage) {
		return Endpoint{}, ErrForbidden
	}
	var out Endpoint
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := webhooksdb.New(tx).GetEndpoint(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		loaded, err := load(ctx, tx, []webhooksdb.WebhookEndpoint{row})
		if err != nil {
			return err
		}
		out = loaded[0]
		return nil
	})
	if err != nil {
		return Endpoint{}, wrap("reading an endpoint", err)
	}
	return out, nil
}

// List returns one page of the tenant's endpoints, newest first, and the
// cursor for the next ("" on the last).
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, cursor string, limit int) ([]Endpoint, string, error) {
	if !m.Role.Can(tenants.WebhookManage) {
		return nil, "", ErrForbidden
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var (
		out  []Endpoint
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		if after != uuid.Nil {
			ok, err := q.EndpointExists(ctx, after)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		rows, err := q.ListEndpoints(ctx, webhooksdb.ListEndpointsParams{After: after, PageSize: int32(limit) + 1}) //nolint:gosec // at most MaxPageSize+1
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out, err = load(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing endpoints", err)
	}
	return out, next, nil
}

// Update changes an endpoint.
func (s *Service) Update(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, c Change) (Endpoint, error) {
	if !m.Role.Can(tenants.WebhookManage) {
		return Endpoint{}, ErrForbidden
	}
	var err error
	if c.URL != nil {
		var url string
		if url, err = ValidURL(*c.URL, s.allowPrivate); err != nil {
			return Endpoint{}, err
		}
		c.URL = &url
	}
	if c.Description != nil {
		var d string
		if d, err = validDescription(*c.Description); err != nil {
			return Endpoint{}, err
		}
		c.Description = &d
	}
	var types []string
	if c.Events != nil {
		if types, err = validEvents(c.Events); err != nil {
			return Endpoint{}, err
		}
	}
	var out Endpoint
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		row, err := q.GetEndpointForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		p := webhooksdb.UpdateEndpointParams{
			ID: id, Url: row.Url, Description: row.Description, Events: row.Events,
			IncludePersonalData: row.IncludePersonalData, PausedAt: row.PausedAt,
		}
		if c.URL != nil {
			p.Url = *c.URL
		}
		if c.Description != nil {
			p.Description = *c.Description
		}
		if types != nil {
			p.Events = types
		}
		if c.IncludePersonalData != nil {
			p.IncludePersonalData = *c.IncludePersonalData
		}
		if c.Paused != nil && *c.Paused != (row.PausedAt != nil) {
			p.PausedAt = nil
			if *c.Paused {
				now := time.Now()
				p.PausedAt = &now
			}
		}
		updated, err := q.UpdateEndpoint(ctx, p)
		if err != nil {
			return err
		}
		meta := map[string]any{}
		if p.Url != row.Url {
			meta["url_changed"] = true
		}
		if !slices.Equal(p.Events, row.Events) {
			meta["events"] = p.Events
		}
		if p.IncludePersonalData != row.IncludePersonalData {
			meta["include_personal_data"] = p.IncludePersonalData
		}
		if (p.PausedAt != nil) != (row.PausedAt != nil) {
			meta["paused"] = p.PausedAt != nil
		}
		if len(meta) > 0 || p.Description != row.Description {
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "webhook.updated", EntityType: "webhook", EntityID: id, Metadata: meta,
			}); err != nil {
				return err
			}
		}
		loaded, err := load(ctx, tx, []webhooksdb.WebhookEndpoint{updated})
		if err != nil {
			return err
		}
		out = loaded[0]
		return nil
	})
	if err != nil {
		return Endpoint{}, wrap("changing an endpoint", err)
	}
	return out, nil
}

// Delete removes an endpoint: nothing more is sent to it.
func (s *Service) Delete(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if !m.Role.Can(tenants.WebhookManage) {
		return ErrForbidden
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		n, err := webhooksdb.New(tx).DeleteEndpoint(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "webhook.deleted", EntityType: "webhook", EntityID: id,
		})
	})
	return wrap("removing an endpoint", err)
}

// RotateSecret gives an endpoint a new secret and returns it.
func (s *Service) RotateSecret(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (string, error) {
	if !m.Role.Can(tenants.WebhookManage) {
		return "", ErrForbidden
	}
	if s.sealer == nil {
		return "", ErrNotConfigured
	}
	secret, err := NewSecret()
	if err != nil {
		return "", err
	}
	sealed, err := s.sealer.Seal(secret, m.Tenant.ID, id)
	if err != nil {
		return "", err
	}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		if _, err := q.GetEndpointForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if err := q.SetEndpointSecret(ctx, webhooksdb.SetEndpointSecretParams{ID: id, SecretSealed: sealed}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "webhook.secret_rotated", EntityType: "webhook", EntityID: id,
		})
	})
	if err != nil {
		return "", wrap("replacing a secret", err)
	}
	return secret, nil
}

// Test queues a test delivery to an endpoint, paused or not.
func (s *Service) Test(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Delivery, error) {
	if !m.Role.Can(tenants.WebhookManage) {
		return Delivery{}, ErrForbidden
	}
	var out Delivery
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		if _, err := q.GetEndpoint(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.CreateDelivery(ctx, webhooksdb.CreateDeliveryParams{EndpointID: id, EventType: TestEvent, Data: []byte("{}"), OccurredAt: time.Now().UTC()})
		if err != nil {
			return err
		}
		if _, err := s.inserter.InsertTx(ctx, tx, DeliverArgs{TenantID: m.Tenant.ID, DeliveryID: row.ID}, nil); err != nil {
			return err
		}
		out = toDelivery(row)
		return nil
	})
	if err != nil {
		return Delivery{}, wrap("queueing a test", err)
	}
	return out, nil
}

// Deliveries returns one page of an endpoint's deliveries from the last
// 30 days, newest first.
func (s *Service) Deliveries(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, cursor string, limit int) ([]Delivery, string, error) {
	if !m.Role.Can(tenants.WebhookManage) {
		return nil, "", ErrForbidden
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	var (
		out  []Delivery
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		if _, err := q.GetEndpoint(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if after != uuid.Nil {
			ok, err := q.DeliveryExists(ctx, webhooksdb.DeliveryExistsParams{EndpointID: id, ID: after})
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		rows, err := q.ListDeliveries(ctx, webhooksdb.ListDeliveriesParams{EndpointID: id, After: after, PageSize: int32(limit) + 1}) //nolint:gosec // at most MaxPageSize+1
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out = make([]Delivery, len(rows))
		for i, r := range rows {
			out[i] = toDelivery(r)
		}
		return nil
	})
	if err != nil {
		return nil, "", wrap("listing deliveries", err)
	}
	return out, next, nil
}

func toDelivery(r webhooksdb.WebhookDelivery) Delivery {
	d := Delivery{
		ID: r.ID, EventType: r.EventType, Status: r.Status, Attempts: int(r.Attempts), Error: r.Error,
		CreatedAt: r.CreatedAt, LastAttemptAt: r.LastAttemptAt, DeliveredAt: r.DeliveredAt,
	}
	if r.ResponseStatus.Valid {
		n := int(r.ResponseStatus.Int32)
		d.ResponseStatus = &n
	}
	return d
}

func load(ctx context.Context, tx pgx.Tx, rows []webhooksdb.WebhookEndpoint) ([]Endpoint, error) {
	var users []uuid.UUID
	for _, r := range rows {
		if r.CreatedBy.Valid {
			users = append(users, r.CreatedBy.UUID)
		}
	}
	people, err := auth.People(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	out := make([]Endpoint, len(rows))
	for i, r := range rows {
		e := Endpoint{
			ID: r.ID, URL: r.Url, Description: r.Description, IncludePersonalData: r.IncludePersonalData,
			Paused: r.PausedAt != nil, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		for _, t := range r.Events {
			e.Events = append(e.Events, events.Type(t))
		}
		if r.CreatedBy.Valid {
			if p, ok := people[r.CreatedBy.UUID]; ok {
				e.CreatedBy = &Teammate{ID: p.ID, DisplayName: p.DisplayName}
			}
		}
		out[i] = e
	}
	return out, nil
}

func validDescription(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxDescriptionRunes || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return "", &InvalidError{Field: "description", Message: fmt.Sprintf("description must be one line of at most %d characters.", MaxDescriptionRunes)}
	}
	return s, nil
}

// validEvents checks the events and returns them in the spec's order,
// each once.
func validEvents(in []events.Type) ([]string, error) {
	if len(in) == 0 {
		return nil, &InvalidError{Field: "events", Required: true, Message: "choose at least one event."}
	}
	for i, t := range in {
		if !t.Valid() {
			return nil, &InvalidError{Field: fmt.Sprintf("events[%d]", i), Message: "not an event Writ sends."}
		}
	}
	var out []string
	for _, t := range events.Types {
		if slices.Contains(in, t) {
			out = append(out, string(t))
		}
	}
	return out, nil
}

func encodeCursor(id uuid.UUID) string { return base64.RawURLEncoding.EncodeToString(id[:]) }

func decodeCursor(cursor string) (uuid.UUID, error) {
	if cursor == "" {
		return uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return uuid.Nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalidCursor
	}
	return id, nil
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	var inv *InvalidError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrTooMany) ||
		errors.Is(err, ErrInvalidCursor) || errors.Is(err, ErrNotConfigured) || errors.As(err, &inv) {
		return err
	}
	return fmt.Errorf("webhooks: %s: %w", doing, err)
}
