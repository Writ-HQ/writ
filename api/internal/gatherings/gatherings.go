// Package gatherings is the events module (decision 0071): events, such
// as town halls, fundraisers and open houses, and who is coming to them.
// It is called gatherings because package events is the webhook
// publisher; its tables are events and event_rsvps.
//
// Every kind of workspace has it. Owners, admins and staff see events and
// who answered (EventRead), and add, change and cancel events, add people
// and check them in (EventWrite); owners and admins delete events
// (EventManage). The public answers on an event's page, confirmed by an
// email link (public.go). What a stranger typed is personal data: never
// log it.
package gatherings

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/gatherings/gatheringsdb"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Limits, which the database also keeps where it can.
const (
	MaxTitleRunes     = 200
	MaxDescRunes      = 8000
	MaxPlaceRunes     = 300
	MaxURLLength      = 500
	MaxCapacity       = 100000
	MaxEventLength    = 7 * 24 * time.Hour
	DefaultPageSize   = 50
	MaxPageSize       = 100
	PendingLifetime   = 7 * 24 * time.Hour
	publicKeyAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
)

var (
	// ErrNotFound means the event, answer or person does not exist in the
	// tenant, or has been deleted.
	ErrNotFound = errors.New("gatherings: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("gatherings: not allowed")
	// ErrInvalidCursor means the cursor was not one this service issued.
	ErrInvalidCursor = errors.New("gatherings: invalid cursor")
	// ErrFull means no place is left at the event.
	ErrFull = errors.New("gatherings: the event is full")
	// ErrMailOff means this deployment cannot send email (MAIL_FROM), so
	// no one could confirm an answer given on an event's page.
	ErrMailOff = errors.New("gatherings: email is not set up on this server")
	// ErrNoSettings means the workspace has no mail settings, which a
	// public event needs: its page says who is asking, and its emails go
	// in the workspace's name.
	ErrNoSettings = errors.New("gatherings: the workspace has no mail settings")
)

// ConflictError means the request clashes with how things stand.
type ConflictError struct{ Message string }

func (e *ConflictError) Error() string { return "gatherings: " + e.Message }

func conflict(msg string) error { return &ConflictError{Message: msg} }

// InvalidError means the input broke a rule; Field names the field.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "gatherings: " + e.Message }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// Teammate is a member of the team as an answer shows them.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Details is what an event is: what, where and when. The team's events
// and their public pages share it.
type Details struct {
	TitleEN, TitleFR             *string
	DescriptionEN, DescriptionFR string
	Place                        string
	StartsAt, EndsAt             time.Time
}

// Event is an event.
type Event struct {
	ID uuid.UUID
	Details
	OnlineURL string
	// Capacity is how many may come; nil for no limit.
	Capacity *int
	Public   bool
	// PublicKey is the key in its page's link.
	PublicKey string
	// Going counts the places taken: going, attended and no-show.
	Going                int
	Waitlisted           int
	CancelledAt          *time.Time
	CreatedAt, UpdatedAt time.Time
}

// Input is an event as sent.
type Input struct {
	Details
	OnlineURL string
	Capacity  *int
	Public    bool
}

// When picks the events a list shows.
type When string

// The lists of events.
const (
	Upcoming When = "upcoming"
	Past     When = "past"
)

// Service implements the events module.
type Service struct {
	db       database.Beginner
	inserter jobs.Inserter
	events   events.Publisher
	mailOn   bool
	now      func() time.Time
}

// NewService returns a Service. inserter queues the emails; mailOn says
// whether this deployment can send email; e, if not nil, is told of
// people added from an event's page.
func NewService(db database.Beginner, inserter jobs.Inserter, e events.Publisher, mailOn bool) *Service {
	return &Service{db: db, inserter: inserter, events: e, mailOn: mailOn, now: time.Now}
}

// WithClock sets the clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// ListEvents returns one page of events, and the cursor for the next page
// ("" for the last).
func (s *Service) ListEvents(ctx context.Context, user auth.User, m tenants.Membership, when When, cursor string, limit int) ([]Event, string, error) {
	if err := allowed(m, tenants.EventRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 || limit > MaxPageSize {
		limit = DefaultPageSize
	}
	var out []Event
	var next string
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		var afterAt *time.Time
		if after != uuid.Nil {
			at, err := q.EventStartsAt(ctx, after)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCursor
			}
			if err != nil {
				return err
			}
			afterAt = &at
		}
		page := gatheringsdb.ListUpcomingEventsParams{Now: s.now(), AfterAt: afterAt, AfterID: after, PageSize: int32(limit + 1)} //nolint:gosec // a page size
		var rows []gatheringsdb.GetEventRow
		if when == Past {
			rows, err = eventRows(q.ListPastEvents(ctx, gatheringsdb.ListPastEventsParams(page)))
		} else {
			rows, err = eventRows(q.ListUpcomingEvents(ctx, page))
		}
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out = make([]Event, len(rows))
		for i, r := range rows {
			out[i] = toEvent(r)
		}
		return nil
	})
	return out, next, wrap("listing events", err)
}

type listedEvent interface {
	gatheringsdb.ListPastEventsRow | gatheringsdb.ListUpcomingEventsRow
}

func eventRows[R listedEvent](got []R, err error) ([]gatheringsdb.GetEventRow, error) {
	out := make([]gatheringsdb.GetEventRow, len(got))
	for i, r := range got {
		out[i] = gatheringsdb.GetEventRow(r)
	}
	return out, err
}

// GetEvent returns an event.
func (s *Service) GetEvent(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Event, error) {
	if err := allowed(m, tenants.EventRead); err != nil {
		return Event{}, err
	}
	var out Event
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := gatheringsdb.New(tx).GetEvent(ctx, id)
		out = toEvent(row)
		return notFoundIfNoRows(err)
	})
	return out, wrap("reading an event", err)
}

// CreateEvent adds an event.
func (s *Service) CreateEvent(ctx context.Context, user auth.User, m tenants.Membership, in Input) (Event, error) {
	if err := allowed(m, tenants.EventWrite); err != nil {
		return Event{}, err
	}
	if err := validEvent(&in); err != nil {
		return Event{}, err
	}
	key, err := newPublicKey()
	if err != nil {
		return Event{}, err
	}
	var out Event
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := needSettings(ctx, tx, in.Public); err != nil {
			return err
		}
		q := gatheringsdb.New(tx)
		id, err := q.CreateEvent(ctx, gatheringsdb.CreateEventParams{
			TitleEn: in.TitleEN, TitleFr: in.TitleFR, DescriptionEn: in.DescriptionEN, DescriptionFr: in.DescriptionFR, Place: in.Place,
			OnlineUrl: in.OnlineURL, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Capacity: capacityOf(in.Capacity), Public: in.Public,
			PublicKey: key, CreatedBy: someone(user.ID),
		})
		if err != nil {
			return err
		}
		row, err := q.GetEvent(ctx, id)
		if err != nil {
			return err
		}
		out = toEvent(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "event.created", EntityType: "event", EntityID: id,
			Metadata: map[string]any{"public": in.Public},
		})
	})
	return out, wrap("adding an event", err)
}

// UpdateEvent replaces everything about an event but its key. A cancelled
// event cannot be changed, and its capacity cannot fall below the places
// taken. More room gives places to the waitlist, in order.
func (s *Service) UpdateEvent(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in Input) (Event, error) {
	if err := allowed(m, tenants.EventWrite); err != nil {
		return Event{}, err
	}
	if err := validEvent(&in); err != nil {
		return Event{}, err
	}
	var out Event
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		was, err := lockEvent(ctx, q, id)
		if err != nil {
			return err
		}
		if was.CancelledAt != nil {
			return conflict("The event is cancelled.")
		}
		if err := needSettings(ctx, tx, in.Public); err != nil {
			return err
		}
		if in.Capacity != nil && was.Going > *in.Capacity {
			return conflict(fmt.Sprintf("%d places are taken: capacity cannot be fewer.", was.Going))
		}
		if err := q.UpdateEvent(ctx, gatheringsdb.UpdateEventParams{
			ID: id, TitleEn: in.TitleEN, TitleFr: in.TitleFR, DescriptionEn: in.DescriptionEN, DescriptionFr: in.DescriptionFR, Place: in.Place,
			OnlineUrl: in.OnlineURL, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Capacity: capacityOf(in.Capacity), Public: in.Public,
		}); err != nil {
			return err
		}
		if err := s.fillFromWaitlist(ctx, tx, id); err != nil {
			return err
		}
		row, err := q.GetEvent(ctx, id)
		if err != nil {
			return err
		}
		out = toEvent(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "event.updated", EntityType: "event", EntityID: id,
			Metadata: map[string]any{"public": in.Public},
		})
	})
	return out, wrap("changing an event", err)
}

// CancelEvent cancels an event not yet over. Its page says so and takes
// no more answers. With notify, those going and waitlisted are told.
func (s *Service) CancelEvent(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, notify bool) (Event, error) {
	if err := allowed(m, tenants.EventWrite); err != nil {
		return Event{}, err
	}
	var out Event
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		was, err := lockEvent(ctx, q, id)
		if err != nil {
			return err
		}
		if was.CancelledAt != nil {
			return conflict("The event is already cancelled.")
		}
		if !was.EndsAt.After(s.now()) {
			return conflict("The event is over.")
		}
		if err := q.CancelEvent(ctx, gatheringsdb.CancelEventParams{ID: id, CancelledBy: someone(user.ID)}); err != nil {
			return err
		}
		if notify && s.mailOn {
			if _, err := s.inserter.InsertTx(ctx, tx, CancelledArgs{TenantID: m.Tenant.ID, EventID: id}, nil); err != nil {
				return err
			}
		}
		row, err := q.GetEvent(ctx, id)
		if err != nil {
			return err
		}
		out = toEvent(row)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "event.cancelled", EntityType: "event", EntityID: id,
			Metadata: map[string]any{"notify": notify},
		})
	})
	return out, wrap("cancelling an event", err)
}

// DeleteEvent deletes an event: its page and links stop working.
func (s *Service) DeleteEvent(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.EventManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		if _, err := q.GetEventForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if err := q.DeleteEvent(ctx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "event.deleted", EntityType: "event", EntityID: id,
		})
	})
	return wrap("deleting an event", err)
}

// needSettings returns ErrNoSettings for a public event in a workspace
// without mail settings.
func needSettings(ctx context.Context, tx pgx.Tx, public bool) error {
	if !public {
		return nil
	}
	settings, err := messaging.SettingsFor(ctx, tx)
	if err != nil {
		return err
	}
	if settings == nil {
		return ErrNoSettings
	}
	return nil
}

func validEvent(in *Input) error {
	if err := validNames(&in.TitleEN, &in.TitleFR, "title", MaxTitleRunes); err != nil {
		return err
	}
	for _, d := range []struct {
		field string
		text  *string
	}{{"description_en", &in.DescriptionEN}, {"description_fr", &in.DescriptionFR}} {
		*d.text = strings.TrimSpace(*d.text)
		if utf8.RuneCountInString(*d.text) > MaxDescRunes || !utf8.ValidString(*d.text) {
			return invalid(d.field, "%s must be at most %d characters.", d.field, MaxDescRunes)
		}
	}
	in.Place = strings.TrimSpace(in.Place)
	if utf8.RuneCountInString(in.Place) > MaxPlaceRunes || strings.ContainsFunc(in.Place, unicode.IsControl) {
		return invalid("place", "place must be one line of at most %d characters.", MaxPlaceRunes)
	}
	in.OnlineURL = strings.TrimSpace(in.OnlineURL)
	if in.OnlineURL != "" && !validURL(in.OnlineURL) {
		return invalid("online_url", "online_url must be an https link of at most %d characters.", MaxURLLength)
	}
	if in.StartsAt.IsZero() {
		return &InvalidError{Field: "starts_at", Required: true, Message: "starts_at is required."}
	}
	if !in.EndsAt.After(in.StartsAt) || in.EndsAt.Sub(in.StartsAt) > MaxEventLength {
		return invalid("ends_at", "ends_at must be after starts_at, and at most 7 days after it.")
	}
	if in.Capacity != nil && (*in.Capacity < 1 || *in.Capacity > MaxCapacity) {
		return invalid("capacity", "capacity must be from 1 to %d, or null for no limit.", MaxCapacity)
	}
	return nil
}

// validURL says whether s is an https link with a host, without spaces,
// that the database will take.
func validURL(s string) bool {
	if len(s) > MaxURLLength || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && strings.HasPrefix(s, "https://") && u.User == nil
}

// validNames trims an English and a French name, each one line of at most
// most characters, and needs at least one.
func validNames(en, fr **string, field string, most int) error {
	for _, n := range []struct {
		field string
		name  **string
	}{{field + "_en", en}, {field + "_fr", fr}} {
		if *n.name == nil {
			continue
		}
		v := strings.TrimSpace(**n.name)
		if v == "" {
			*n.name = nil
			continue
		}
		if utf8.RuneCountInString(v) > most || strings.ContainsFunc(v, unicode.IsControl) {
			return invalid(n.field, "%s must be one line of at most %d characters.", n.field, most)
		}
		*n.name = &v
	}
	if *en == nil && *fr == nil {
		return &InvalidError{Field: field + "_en", Required: true, Message: field + "_en or " + field + "_fr is required."}
	}
	return nil
}

// lockedEvent is a live event, locked for the transaction, with the
// places taken.
type lockedEvent struct {
	ID               uuid.UUID
	StartsAt, EndsAt time.Time
	Capacity         *int
	Going            int
	CancelledAt      *time.Time
}

// full says whether no place is left.
func (e lockedEvent) full() bool { return e.Capacity != nil && e.Going >= *e.Capacity }

func lockEvent(ctx context.Context, q *gatheringsdb.Queries, id uuid.UUID) (lockedEvent, error) {
	if _, err := q.GetEventForUpdate(ctx, id); err != nil {
		return lockedEvent{}, notFoundIfNoRows(err)
	}
	row, err := q.GetEvent(ctx, id)
	if err != nil {
		return lockedEvent{}, err
	}
	return lockedEvent{
		ID: row.ID, StartsAt: row.StartsAt, EndsAt: row.EndsAt, Capacity: capacityFrom(row.Capacity), Going: int(row.Going),
		CancelledAt: row.CancelledAt,
	}, nil
}

func toEvent(r gatheringsdb.GetEventRow) Event {
	return Event{
		ID: r.ID, Details: detailsOf(r), OnlineURL: r.OnlineUrl, Capacity: capacityFrom(r.Capacity), Public: r.Public,
		PublicKey: r.PublicKey, Going: int(r.Going), Waitlisted: int(r.Waitlisted), CancelledAt: r.CancelledAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func detailsOf(r gatheringsdb.GetEventRow) Details {
	return Details{
		TitleEN: r.TitleEn, TitleFR: r.TitleFr, DescriptionEN: r.DescriptionEn, DescriptionFR: r.DescriptionFr, Place: r.Place,
		StartsAt: r.StartsAt, EndsAt: r.EndsAt,
	}
}

func capacityOf(c *int) pgtype.Int4 {
	if c == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*c), Valid: true} //nolint:gosec // checked against MaxCapacity
}

func capacityFrom(c pgtype.Int4) *int {
	if !c.Valid {
		return nil
	}
	n := int(c.Int32)
	return &n
}

// title is an event's title in a language, or the other's.
func title(en, fr *string, language string) string {
	if language == "fr" && fr != nil {
		return *fr
	}
	if en != nil {
		return *en
	}
	if fr != nil {
		return *fr
	}
	return ""
}

// newPublicKey returns an event page's key: 12 random letters and digits.
func newPublicKey() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = publicKeyAlphabet[int(b)%len(publicKeyAlphabet)]
	}
	return string(out), nil
}

func encodeCursor(id uuid.UUID) string { return base64.RawURLEncoding.EncodeToString(id[:]) }

func decodeCursor(c string) (uuid.UUID, error) {
	if c == "" {
		return uuid.Nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || len(raw) != 16 {
		return uuid.Nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrInvalidCursor
	}
	return id, nil
}

func someone(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }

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
	var con *ConflictError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCursor) || errors.Is(err, ErrFull) ||
		errors.Is(err, ErrMailOff) || errors.Is(err, ErrNoSettings) || errors.As(err, &inv) || errors.As(err, &con) {
		return err
	}
	return fmt.Errorf("gatherings: %s: %w", doing, err)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
