// Package activities is the activities module (decision 0054): calls,
// meetings, visits, emails, letters and notes on a person's record.
//
// Logging one is PersonWrite (owners, admins and staff). Whoever logged an
// activity may change or delete it; owners and admins may change or delete
// any (ActivityManage). The summary and details are personal data: never
// log them.
package activities

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/activities/activitiesdb"
	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Limits, which the database also keeps.
const (
	MaxSummaryRunes = 200
	MaxDetailsRunes = 10000
	// FutureSlack is how far ahead of now an activity may be dated, for
	// clocks that disagree a little.
	FutureSlack = 5 * time.Minute
)

// Kind is what kind of thing happened. The values match the ActivityKind
// enum in the API contract and the database's check.
type Kind string

// The kinds.
const (
	KindCall    Kind = "call"
	KindMeeting Kind = "meeting"
	KindVisit   Kind = "visit"
	KindEmail   Kind = "email"
	KindLetter  Kind = "letter"
	KindNote    Kind = "note"
	KindOther   Kind = "other"
)

// Kinds lists every kind.
var Kinds = []Kind{KindCall, KindMeeting, KindVisit, KindEmail, KindLetter, KindNote, KindOther}

func (k Kind) valid() bool {
	for _, v := range Kinds {
		if k == v {
			return true
		}
	}
	return false
}

var (
	// ErrNotFound means the person or activity does not exist in the
	// tenant, or has been deleted.
	ErrNotFound = errors.New("activities: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("activities: not allowed")
)

// InvalidError means the input broke a rule; Field names the field.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "activities: " + e.Message }

// Teammate is a member of the team as an activity shows them.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Activity is something that happened with a person.
type Activity struct {
	ID         uuid.UUID
	PersonID   uuid.UUID
	Kind       Kind
	Summary    string
	Details    string
	OccurredAt time.Time
	RecordedBy *Teammate
	// Editable is whether the caller may change or delete it.
	Editable  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Input is an activity as sent. A nil field of a change stays as it is;
// a new activity needs Kind and Summary, and OccurredAt defaults to now.
type Input struct {
	Kind       *Kind
	Summary    *string
	Details    *string
	OccurredAt *time.Time
}

// Service implements the activities module.
type Service struct {
	db  database.Beginner
	now func() time.Time
}

// NewService returns a Service.
func NewService(db database.Beginner) *Service {
	return &Service{db: db, now: time.Now}
}

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

// Create logs an activity on a live person.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, in Input) (Activity, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Activity{}, err
	}
	if in.Kind == nil {
		return Activity{}, &InvalidError{Field: "kind", Required: true, Message: "kind is required."}
	}
	if in.Summary == nil {
		return Activity{}, &InvalidError{Field: "summary", Required: true, Message: "summary is required."}
	}
	now := s.now()
	v := values{kind: *in.Kind, summary: *in.Summary, occurredAt: now}
	if in.Details != nil {
		v.details = *in.Details
	}
	if in.OccurredAt != nil {
		v.occurredAt = *in.OccurredAt
	}
	v, err := v.valid(now)
	if err != nil {
		return Activity{}, err
	}
	var out Activity
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		people, err := contacts.Names(ctx, tx, []uuid.UUID{personID})
		if err != nil {
			return err
		}
		if _, ok := people[personID]; !ok {
			return ErrNotFound
		}
		row, err := activitiesdb.New(tx).CreateActivity(ctx, activitiesdb.CreateActivityParams{
			PersonID: personID, Kind: string(v.kind), Summary: v.summary, Details: v.details,
			OccurredAt: v.occurredAt, RecordedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		list, err := toActivities(ctx, tx, user, m, []activitiesdb.Activity{row})
		if err != nil {
			return err
		}
		out = list[0]
		return nil
	})
	if err != nil {
		return Activity{}, wrap("logging an activity", err)
	}
	return out, nil
}

// Update changes an activity the caller may change.
func (s *Service) Update(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in Input) (Activity, error) {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return Activity{}, err
	}
	now := s.now()
	var out Activity
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := activitiesdb.New(tx)
		row, err := s.changeable(ctx, tx, q, user, m, id)
		if err != nil {
			return err
		}
		v := values{kind: Kind(row.Kind), summary: row.Summary, details: row.Details, occurredAt: row.OccurredAt}
		if in.Kind != nil {
			v.kind = *in.Kind
		}
		if in.Summary != nil {
			v.summary = *in.Summary
		}
		if in.Details != nil {
			v.details = *in.Details
		}
		if in.OccurredAt != nil {
			v.occurredAt = *in.OccurredAt
		} else {
			// Unchanged, so it is not checked against now: an activity
			// logged a moment ahead stays valid.
			now = maxTime(now, v.occurredAt.Add(-FutureSlack))
		}
		if v, err = v.valid(now); err != nil {
			return err
		}
		row, err = q.UpdateActivity(ctx, activitiesdb.UpdateActivityParams{
			ID: id, Kind: string(v.kind), Summary: v.summary, Details: v.details, OccurredAt: v.occurredAt,
		})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		list, err := toActivities(ctx, tx, user, m, []activitiesdb.Activity{row})
		if err != nil {
			return err
		}
		out = list[0]
		return nil
	})
	if err != nil {
		return Activity{}, wrap("changing an activity", err)
	}
	return out, nil
}

// Delete deletes an activity the caller may change, and records that in
// the audit log, by id only.
func (s *Service) Delete(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.PersonWrite); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := activitiesdb.New(tx)
		row, err := s.changeable(ctx, tx, q, user, m, id)
		if err != nil {
			return err
		}
		if n, err := q.DeleteActivity(ctx, id); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "activity.deleted", EntityType: "activity", EntityID: id,
			Metadata: map[string]any{"person_id": row.PersonID.String(), "kind": row.Kind},
		})
	})
	if err != nil {
		return wrap("deleting an activity", err)
	}
	return nil
}

// changeable reads and locks a live activity of a live person that the
// caller may change: their own, or any with ActivityManage. One they may
// not change is ErrForbidden; one that is not there, ErrNotFound.
func (s *Service) changeable(ctx context.Context, tx pgx.Tx, q *activitiesdb.Queries, user auth.User, m tenants.Membership, id uuid.UUID) (activitiesdb.Activity, error) {
	row, err := q.GetActivityForUpdate(ctx, id)
	if err != nil {
		return row, notFoundIfNoRows(err)
	}
	people, err := contacts.Names(ctx, tx, []uuid.UUID{row.PersonID})
	if err != nil {
		return row, err
	}
	if _, ok := people[row.PersonID]; !ok {
		return row, ErrNotFound
	}
	if !editable(user, m, row) {
		return row, ErrForbidden
	}
	return row, nil
}

func editable(user auth.User, m tenants.Membership, row activitiesdb.Activity) bool {
	if !m.Role.Can(tenants.PersonWrite) {
		return false
	}
	return m.Role.Can(tenants.ActivityManage) || (row.RecordedBy.Valid && row.RecordedBy.UUID == user.ID)
}

// values are an activity's fields being checked.
type values struct {
	kind       Kind
	summary    string
	details    string
	occurredAt time.Time
}

func (v values) valid(now time.Time) (values, error) {
	if !v.kind.valid() {
		return v, &InvalidError{Field: "kind", Message: "kind must be call, meeting, visit, email, letter, note or other."}
	}
	v.summary = strings.TrimSpace(v.summary)
	if v.summary == "" {
		return v, &InvalidError{Field: "summary", Required: true, Message: "summary is required."}
	}
	if utf8.RuneCountInString(v.summary) > MaxSummaryRunes || strings.ContainsFunc(v.summary, unicode.IsControl) || !utf8.ValidString(v.summary) {
		return v, &InvalidError{Field: "summary", Message: fmt.Sprintf("summary must be one line of at most %d characters.", MaxSummaryRunes)}
	}
	v.details = strings.TrimSpace(v.details)
	if utf8.RuneCountInString(v.details) > MaxDetailsRunes || !utf8.ValidString(v.details) || strings.ContainsFunc(v.details, badControl) {
		return v, &InvalidError{Field: "details", Message: fmt.Sprintf("details must be text of at most %d characters.", MaxDetailsRunes)}
	}
	if v.occurredAt.After(now.Add(FutureSlack)) {
		return v, &InvalidError{Field: "occurred_at", Message: "occurred_at cannot be in the future."}
	}
	if v.occurredAt.Before(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return v, &InvalidError{Field: "occurred_at", Message: "occurred_at is too long ago."}
	}
	// The database keeps microseconds.
	v.occurredAt = v.occurredAt.Truncate(time.Microsecond)
	return v, nil
}

// badControl allows line breaks and tabs in details, and nothing else of
// the control characters.
func badControl(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func toActivities(ctx context.Context, tx pgx.Tx, user auth.User, m tenants.Membership, rows []activitiesdb.Activity) ([]Activity, error) {
	var ids []uuid.UUID
	for _, row := range rows {
		if row.RecordedBy.Valid {
			ids = append(ids, row.RecordedBy.UUID)
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Activity, len(rows))
	for i, row := range rows {
		out[i] = Activity{
			ID: row.ID, PersonID: row.PersonID, Kind: Kind(row.Kind), Summary: row.Summary, Details: row.Details,
			OccurredAt: row.OccurredAt, Editable: editable(user, m, row), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		}
		if row.RecordedBy.Valid {
			out[i].RecordedBy = &Teammate{ID: row.RecordedBy.UUID, DisplayName: team[row.RecordedBy.UUID].DisplayName}
		}
	}
	return out, nil
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// wrap keeps the module's own errors as they are, for the handler, and
// says what was being done for the rest.
func wrap(doing string, err error) error {
	var invalid *InvalidError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.As(err, &invalid) {
		return err
	}
	return fmt.Errorf("activities: %s: %w", doing, err)
}
