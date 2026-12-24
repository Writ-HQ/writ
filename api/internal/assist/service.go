package assist

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Kind names one of Writ's assistants. The values match the AssistantKind
// enum in the API contract.
type Kind string

// The assistants.
const (
	ComplianceCheck Kind = "compliance_check"
	Intake          Kind = "intake"
	Briefing        Kind = "briefing"
	CaseAgentKind   Kind = "case_agent"
	Ask             Kind = "ask"
)

// Definition is what Writ knows about an assistant: whether it is built,
// and which permissions see and act on its work. A suggestion is decided
// with the permission of what it works on, so the assistant never lets
// anyone do more than they could by hand.
type Definition struct {
	Kind Kind
	// Built is false until the assistant is written; it cannot be turned
	// on before.
	Built bool
	// Read sees its suggestions; Act approves or dismisses them.
	Read, Act tenants.Permission
}

// Assistants is every assistant, in the order the settings page shows
// them (decision 0094).
var Assistants = []Definition{
	{Kind: ComplianceCheck, Built: true, Read: tenants.MailingWrite, Act: tenants.MailingWrite},
	{Kind: Intake, Built: true, Read: tenants.CaseRead, Act: tenants.CaseWrite},
	{Kind: Briefing, Built: true, Read: tenants.AssistManage, Act: tenants.AssistManage},
	{Kind: CaseAgentKind, Built: true, Read: tenants.CaseRead, Act: tenants.CaseWrite},
	// Ask Writ makes no suggestions: it answers whoever asks (decision 0102).
	{Kind: Ask, Built: true, Read: tenants.CaseRead, Act: tenants.CaseRead},
}

// Lookup returns the assistant named kind.
func Lookup(kind Kind) (Definition, bool) {
	for _, d := range Assistants {
		if d.Kind == kind {
			return d, true
		}
	}
	return Definition{}, false
}

// Limits.
const (
	DefaultPageSize = 50
	MaxPageSize     = 100
	// MaxBodyBytes is the largest suggestion the database keeps.
	MaxBodyBytes = 65536
	// SuggestionsKept is how long a suggestion is kept, decided or not,
	// before the purge removes it.
	SuggestionsKept = 90 * 24 * time.Hour
	// UsageKept is how long the daily token counts are kept.
	UsageKept = 400 * 24 * time.Hour
	// DefaultMonthlyTokens is a workspace's allowance a month, input and
	// output together, unless ASSIST_MONTHLY_TOKENS says otherwise.
	DefaultMonthlyTokens = 20_000_000
)

var (
	// ErrNotFound means no such assistant or suggestion in the tenant.
	ErrNotFound = errors.New("assist: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("assist: not allowed")
	// ErrUnavailable means the assistant is not built yet.
	ErrUnavailable = errors.New("assist: the assistant is not available yet")
	// ErrNotConfigured means this server has no AI model.
	ErrNotConfigured = errors.New("assist: this server has no AI model")
	// ErrNotPending means the suggestion was already decided, or ran out.
	ErrNotPending = errors.New("assist: the suggestion is no longer waiting")
	// ErrInvalidCursor means the cursor was not one this service issued.
	ErrInvalidCursor = errors.New("assist: invalid cursor")
)

// Setting is an assistant's switch in one workspace.
type Setting struct {
	Kind      Kind
	Available bool
	Enabled   bool
	// UpdatedAt is nil for a switch never saved.
	UpdatedAt *time.Time
}

// Suggestion is an assistant's proposal. Body is the assistant's work and
// may hold personal data: never log it.
type Suggestion struct {
	ID          uuid.UUID
	Kind        Kind
	SubjectType string
	SubjectID   uuid.UUID
	PersonID    *uuid.UUID
	Status      string
	Body        json.RawMessage
	DecidedBy   *uuid.UUID
	DecidedAt   *time.Time
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

// Filter narrows a list of suggestions. Each field applies when set.
type Filter struct {
	Kind        Kind
	SubjectType string
	SubjectID   uuid.UUID
	Pending     *bool
}

// Service implements the assist module.
type Service struct {
	db         database.Beginner
	inserter   jobs.Inserter
	configured bool
	now        func() time.Time
	intake     IntakeServices
	caseAgent  CaseAgentServices
	plans      PlanServices
	mail       bool
}

// NewService returns a Service. inserter queues the assistants' jobs;
// configured says whether this server has an AI model (ASSIST_MODEL or
// ASSIST_DIR).
func NewService(db database.Beginner, inserter jobs.Inserter, configured bool) *Service {
	return &Service{db: db, inserter: inserter, configured: configured, now: time.Now}
}

// WithClock sets the service's clock, for tests.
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

// Settings returns every assistant's switch in the workspace.
func (s *Service) Settings(ctx context.Context, user auth.User, m tenants.Membership) ([]Setting, error) {
	if err := allowed(m, tenants.AssistManage); err != nil {
		return nil, err
	}
	var rows []assistdb.AssistSetting
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = assistdb.New(tx).ListSettings(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	saved := make(map[Kind]assistdb.AssistSetting, len(rows))
	for _, r := range rows {
		saved[Kind(r.Assistant)] = r
	}
	out := make([]Setting, len(Assistants))
	for i, d := range Assistants {
		out[i] = Setting{Kind: d.Kind, Available: d.Built && s.configured}
		if r, ok := saved[d.Kind]; ok {
			at := r.UpdatedAt
			out[i].Enabled, out[i].UpdatedAt = r.Enabled, &at
		}
	}
	return out, nil
}

// Set turns an assistant on or off. Turning one on needs it built and an
// AI model on this server; turning off always works. Recorded in the
// audit log.
func (s *Service) Set(ctx context.Context, user auth.User, m tenants.Membership, kind Kind, enabled bool) (Setting, error) {
	if err := allowed(m, tenants.AssistManage); err != nil {
		return Setting{}, err
	}
	d, ok := Lookup(kind)
	if !ok {
		return Setting{}, ErrNotFound
	}
	if enabled && !d.Built {
		return Setting{}, ErrUnavailable
	}
	if enabled && !s.configured {
		return Setting{}, ErrNotConfigured
	}
	var row assistdb.AssistSetting
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		row, err = assistdb.New(tx).SetSetting(ctx, assistdb.SetSettingParams{
			Assistant: string(kind), Enabled: enabled, ChangedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		action := "assistant.turned_off"
		if enabled {
			action = "assistant.turned_on"
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: action, EntityType: "assistant", EntityID: row.ID,
			Metadata: map[string]any{"assistant": string(kind)},
		})
	})
	if err != nil {
		return Setting{}, err
	}
	at := row.UpdatedAt
	return Setting{Kind: kind, Available: d.Built && s.configured, Enabled: row.Enabled, UpdatedAt: &at}, nil
}

// Enabled says whether the workspace has turned the assistant on. It is
// for the worker, inside a transaction of the tenant (WithTenant or
// WithSystem). An assistant not built is never on.
func Enabled(ctx context.Context, tx pgx.Tx, kind Kind) (bool, error) {
	if d, ok := Lookup(kind); !ok || !d.Built {
		return false, nil
	}
	return assistdb.New(tx).IsEnabled(ctx, string(kind))
}

// NewSuggestion is what an assistant proposes.
type NewSuggestion struct {
	Kind        Kind
	SubjectType string
	SubjectID   uuid.UUID
	// PersonID is the person it concerns, if any: erasing them removes it.
	PersonID *uuid.UUID
	// Body is the assistant's work, a JSON object.
	Body any
	// RequestedBy is who started the work; nil when a switch did.
	RequestedBy *uuid.UUID
	// Lasts is how long it waits for a decision.
	Lasts time.Duration
}

// Suggest records a suggestion inside the caller's tenant transaction.
func Suggest(ctx context.Context, tx pgx.Tx, now time.Time, in NewSuggestion) (Suggestion, error) {
	if _, ok := Lookup(in.Kind); !ok {
		return Suggestion{}, fmt.Errorf("assist: no assistant %q", in.Kind)
	}
	body, err := json.Marshal(in.Body)
	if err != nil {
		return Suggestion{}, fmt.Errorf("assist: encoding a suggestion: %w", err)
	}
	if len(body) == 0 || body[0] != '{' {
		return Suggestion{}, errors.New("assist: a suggestion's body must be a JSON object")
	}
	if len(body) > MaxBodyBytes {
		return Suggestion{}, fmt.Errorf("assist: a suggestion of %d bytes is over the limit", len(body))
	}
	if in.Lasts <= 0 {
		return Suggestion{}, errors.New("assist: a suggestion needs a time to wait")
	}
	row, err := assistdb.New(tx).CreateSuggestion(ctx, assistdb.CreateSuggestionParams{
		Assistant: string(in.Kind), SubjectType: in.SubjectType, SubjectID: in.SubjectID,
		PersonID: nullID(in.PersonID), Body: body, RequestedBy: nullID(in.RequestedBy),
		ExpiresAt: now.Add(in.Lasts),
	})
	if err != nil {
		return Suggestion{}, err
	}
	return fromRow(row, now), nil
}

// Approve marks a waiting suggestion approved, inside the transaction in
// which the assistant's module does what it proposed. ErrNotPending means
// it was decided already or ran out.
func Approve(ctx context.Context, tx pgx.Tx, now time.Time, id, userID uuid.UUID) (Suggestion, error) {
	return decide(ctx, tx, now, id, userID, "approved")
}

func decide(ctx context.Context, tx pgx.Tx, now time.Time, id, userID uuid.UUID, status string) (Suggestion, error) {
	q := assistdb.New(tx)
	row, err := q.DecideSuggestion(ctx, assistdb.DecideSuggestionParams{
		Status: status, DecidedBy: uuid.NullUUID{UUID: userID, Valid: true}, ID: id,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := q.GetSuggestion(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return Suggestion{}, ErrNotFound
		} else if err != nil {
			return Suggestion{}, err
		}
		return Suggestion{}, ErrNotPending
	}
	if err != nil {
		return Suggestion{}, err
	}
	return fromRow(row, now), nil
}

// Dismiss throws a waiting suggestion away. Recorded in the audit log.
func (s *Service) Dismiss(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Suggestion, error) {
	var out Suggestion
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := assistdb.New(tx).GetSuggestionForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		d, ok := Lookup(Kind(row.Assistant))
		if !ok || !m.Role.Can(d.Read) {
			return ErrNotFound
		}
		if !m.Role.Can(d.Act) {
			return ErrForbidden
		}
		if out, err = decide(ctx, tx, s.now(), id, user.ID, "dismissed"); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "suggestion.dismissed", EntityType: "suggestion", EntityID: id,
			Metadata: map[string]any{"assistant": row.Assistant},
		})
	})
	return out, err
}

// List returns one page of the suggestions the caller's role may see, and
// the cursor for the next, "" on the last.
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, f Filter, cursor string, limit int) ([]Suggestion, string, error) {
	var kinds []string
	for _, d := range Assistants {
		if (f.Kind == "" || f.Kind == d.Kind) && m.Role.Can(d.Read) {
			kinds = append(kinds, string(d.Kind))
		}
	}
	if len(kinds) == 0 {
		return nil, "", ErrForbidden
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	before, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	params := assistdb.ListSuggestionsParams{Assistants: kinds, Before: nullID(before), PageSize: int32(limit + 1)}
	if f.SubjectType != "" {
		params.SubjectType, params.SubjectID = &f.SubjectType, uuid.NullUUID{UUID: f.SubjectID, Valid: true}
	}
	if f.Pending != nil {
		params.Pending = pgtype.Bool{Bool: *f.Pending, Valid: true}
	}
	var rows []assistdb.AssistSuggestion
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = assistdb.New(tx).ListSuggestions(ctx, params)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = encodeCursor(rows[limit-1].ID)
	}
	now := s.now()
	out := make([]Suggestion, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r, now)
	}
	return out, next, nil
}

func fromRow(r assistdb.AssistSuggestion, now time.Time) Suggestion {
	status := r.Status
	if status == "pending" && !r.ExpiresAt.After(now) {
		status = "expired"
	}
	return Suggestion{
		ID: r.ID, Kind: Kind(r.Assistant), SubjectType: r.SubjectType, SubjectID: r.SubjectID,
		PersonID: idPtr(r.PersonID), Status: status, Body: r.Body, DecidedBy: idPtr(r.DecidedBy),
		DecidedAt: r.DecidedAt, ExpiresAt: r.ExpiresAt, CreatedAt: r.CreatedAt,
	}
}

func nullID(id *uuid.UUID) uuid.NullUUID {
	if id == nil || *id == uuid.Nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func idPtr(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	return &id.UUID
}

func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeCursor(cursor string) (*uuid.UUID, error) {
	if cursor == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	id, err := uuid.FromBytes(raw)
	if err != nil || id == uuid.Nil {
		return nil, ErrInvalidCursor
	}
	return &id, nil
}
