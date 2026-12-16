// Package memberships is the memberships module (decision 0062): the kinds
// of membership a workspace offers, its people's memberships of them, and
// every term, paid by hand or through a payment link.
//
// It is part of the nonprofit pack. Owners, admins and staff read and
// record memberships (MembershipRead, MembershipWrite); owners and admins
// manage types and delete mistakes (MembershipManage). Days are on the
// tenant's clock. Notes may name people: never log them.
package memberships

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
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/memberships/membershipsdb"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Limits, which the database also keeps where it can.
const (
	MaxTypes        = 50
	MaxNameRunes    = 100
	MaxNoteRunes    = 500
	MinPriceCents   = 100
	MaxPriceCents   = 10_000_000
	MaxAmountCents  = 10_000_000
	DefaultPageSize = 50
	MaxPageSize     = 100
	// EndingDays is how near its last day a membership is "ending", and
	// how long after it Today still counts it as lapsed.
	EndingDays = 30
	// MaxDaysAhead is how far ahead a first term may start.
	MaxDaysAhead = 30
)

// Terms are the lengths a type's terms may have, in months.
var Terms = []int{1, 3, 6, 12, 24}

var (
	// ErrNotFound means the type or membership does not exist in the
	// tenant, or the membership has been deleted.
	ErrNotFound = errors.New("memberships: not found")
	// ErrForbidden means the caller's role does not allow this.
	ErrForbidden = errors.New("memberships: not allowed")
	// ErrInvalidCursor means the cursor was not one this service issued.
	ErrInvalidCursor = errors.New("memberships: invalid cursor")
)

// ConflictError means the request clashes with how things stand.
type ConflictError struct{ Message string }

func (e *ConflictError) Error() string { return "memberships: " + e.Message }

func conflict(msg string) error { return &ConflictError{Message: msg} }

// InvalidError means the input broke a rule; Field names the field.
type InvalidError struct {
	Field    string
	Required bool
	Message  string
}

func (e *InvalidError) Error() string { return "memberships: " + e.Message }

func invalid(field, format string, args ...any) error {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// Status is how a membership stands on a day.
type Status string

// The statuses.
const (
	Pending   Status = "pending"
	Active    Status = "active"
	Ending    Status = "ending"
	Lapsed    Status = "lapsed"
	Cancelled Status = "cancelled"
)

// PaidBy is how a term was paid.
type PaidBy string

// The ways a term is paid.
const (
	PaidByPayment   PaidBy = "payment"
	PaidByCash      PaidBy = "cash"
	PaidByCheque    PaidBy = "cheque"
	PaidByEtransfer PaidBy = "etransfer"
	PaidByOther     PaidBy = "other"
	PaidByFree      PaidBy = "free"
	// PaidLater makes a membership with no term yet, waiting for a payment.
	PaidLater PaidBy = "later"
)

// byHand are the ways a term may be recorded by hand.
var byHand = map[PaidBy]bool{PaidByCash: true, PaidByCheque: true, PaidByEtransfer: true, PaidByOther: true, PaidByFree: true}

// Type is a kind of membership.
type Type struct {
	ID         uuid.UUID
	NameEN     *string
	NameFR     *string
	TermMonths *int
	PriceCents *int64
	Archived   bool
	// Members counts its memberships that hold today.
	Members   int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TypeInput is a type as sent.
type TypeInput struct {
	NameEN     *string
	NameFR     *string
	TermMonths *int
	PriceCents *int64
	Archived   bool
}

// Teammate is a member of the team as a membership shows them.
type Teammate struct {
	ID          uuid.UUID
	DisplayName string
}

// Person is the member. A deleted person has no names.
type Person struct {
	ID                  uuid.UUID
	FirstName, LastName string
	Deleted             bool
}

// Term is one term of a membership.
type Term struct {
	ID          uuid.UUID
	StartsOn    time.Time
	EndsOn      *time.Time
	PaidBy      PaidBy
	PaymentID   *uuid.UUID
	AmountCents *int64
	Note        string
	RecordedBy  *Teammate
	CreatedAt   time.Time
}

// Membership is a person's membership of one type.
type Membership struct {
	ID          uuid.UUID
	Person      Person
	TypeID      uuid.UUID
	Status      Status
	JoinedOn    *time.Time
	EndsOn      *time.Time
	CancelledAt *time.Time
	CancelledBy *Teammate
	// Terms are latest first, and only filled for a single membership.
	Terms []Term
	// MonthlyPayments says whether monthly payments still pay for it, or
	// are about to; only for a single membership, nil in a list.
	MonthlyPayments *bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// New is a membership as sent.
type New struct {
	PersonID    uuid.UUID
	TypeID      uuid.UUID
	StartsOn    *time.Time
	PaidBy      PaidBy
	AmountCents *int64
	Note        string
}

// Renewal is a renewal recorded by hand.
type Renewal struct {
	PaidBy      PaidBy
	AmountCents *int64
	Note        string
}

// Filter chooses memberships to list.
type Filter struct {
	Status   *Status
	TypeID   *uuid.UUID
	PersonID *uuid.UUID
}

// PaymentRequester makes payment links, and stops the monthly payments
// a membership no longer needs: payments.Service.
type PaymentRequester interface {
	CreatePayment(ctx context.Context, user auth.User, m tenants.Membership, in payments.PaymentInput) (payments.Payment, error)
	StopForPurpose(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, p payments.Purpose) error
}

// stopPayments stops the monthly payments asked for a membership, inside
// tx (decision 0089). Without payments (the worker), there are none to
// stop.
func (s *Service) stopPayments(ctx context.Context, tx pgx.Tx, tenantID, userID, membershipID uuid.UUID) error {
	if s.payments == nil {
		return nil
	}
	return s.payments.StopForPurpose(ctx, tx, tenantID, userID, payments.Purpose{Kind: payments.PurposeMembership, ID: membershipID})
}

// Service implements the memberships module.
type Service struct {
	db       database.Beginner
	events   events.Publisher
	payments PaymentRequester
	now      func() time.Time
}

// NewService returns a Service. payments makes payment links; events, if
// not nil, is told of memberships started, renewed and cancelled.
func NewService(db database.Beginner, p PaymentRequester, e events.Publisher) *Service {
	return &Service{db: db, payments: p, events: e, now: time.Now}
}

// WithClock sets the clock "today" comes from, for tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func allowed(m tenants.Membership, ps ...tenants.Permission) error {
	for _, p := range ps {
		if !m.Role.Can(p) {
			return ErrForbidden
		}
	}
	return nil
}

// StatusOn says how a membership stands on a day. A membership of a
// one-month type is never ending: a monthly payment renews it.
func StatusOn(joined, ends, cancelled *time.Time, monthly bool, today time.Time) Status {
	switch {
	case cancelled != nil:
		return Cancelled
	case joined == nil:
		return Pending
	case ends == nil:
		return Active
	case ends.Before(today):
		return Lapsed
	case !monthly && !ends.After(today.AddDate(0, 0, EndingDays)):
		return Ending
	default:
		return Active
	}
}

// TermEnd is the last day of a term that starts on start and lasts months
// (nil for life). The next term would start the same day of the month,
// or the month's last day when it is shorter, so a term that starts on
// January 31 lasts until February 27 (28 in a leap year).
func TermEnd(start time.Time, months *int) *time.Time {
	if months == nil {
		return nil
	}
	y, m, d := start.Date()
	first := time.Date(y, m+time.Month(*months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	next := time.Date(first.Year(), first.Month(), min(d, last), 0, 0, 0, 0, time.UTC)
	end := next.AddDate(0, 0, -1)
	return &end
}

// EndingAndLapsed counts the memberships, not cancelled, whose last day is
// within EndingDays, and those whose last day was in the past EndingDays:
// what Today shows. Nothing for a workspace without the nonprofit pack or
// a role that may not read memberships.
func (s *Service) EndingAndLapsed(ctx context.Context, user auth.User, m tenants.Membership) (ending, lapsed int64, err error) {
	if !m.Tenant.Kind.Has(tenants.PackNonprofit) || !m.Role.Can(tenants.MembershipRead) {
		return 0, 0, nil
	}
	var c Counts
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		c, err = CountsOn(ctx, tx, m.Tenant.Today(s.now()))
		return err
	})
	return c.Ending, c.Lapsed, wrap("counting memberships ending", err)
}

// ---- Types ----

// ListTypes returns every type, archived ones last.
func (s *Service) ListTypes(ctx context.Context, user auth.User, m tenants.Membership) ([]Type, error) {
	if err := allowed(m, tenants.MembershipRead); err != nil {
		return nil, err
	}
	var out []Type
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		rows, err := membershipsdb.New(tx).ListTypes(ctx, membershipsdb.ListTypesParams{Today: m.Tenant.Today(s.now())})
		if err != nil {
			return err
		}
		out = make([]Type, len(rows))
		for i, r := range rows {
			out[i] = typeOf(r)
		}
		return nil
	})
	return out, wrap("listing membership types", err)
}

// CreateType adds a type.
func (s *Service) CreateType(ctx context.Context, user auth.User, m tenants.Membership, in TypeInput) (Type, error) {
	if err := allowed(m, tenants.MembershipManage); err != nil {
		return Type{}, err
	}
	if err := validType(&in); err != nil {
		return Type{}, err
	}
	var out Type
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := membershipsdb.New(tx)
		n, err := q.CountTypes(ctx)
		if err != nil {
			return err
		}
		if n >= MaxTypes {
			return conflict(fmt.Sprintf("A workspace has at most %d membership types.", MaxTypes))
		}
		row, err := q.CreateType(ctx, membershipsdb.CreateTypeParams{
			NameEn: in.NameEN, NameFr: in.NameFR, TermMonths: nullMonths(in.TermMonths), PriceCents: nullCents(in.PriceCents),
			CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		out = toType(row, 0)
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "membership_type.created", EntityType: "membership_type", EntityID: row.ID,
		})
	})
	return out, wrap("adding a membership type", err)
}

// UpdateType replaces a type's names, term and price, and archives it or
// takes it out of the archive.
func (s *Service) UpdateType(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in TypeInput) (Type, error) {
	if err := allowed(m, tenants.MembershipManage); err != nil {
		return Type{}, err
	}
	if err := validType(&in); err != nil {
		return Type{}, err
	}
	var out Type
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := membershipsdb.New(tx)
		was, err := q.GetTypeForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if nullMonths(in.TermMonths) != was.TermMonths {
			used, err := q.TypeHasMemberships(ctx, id)
			if err != nil {
				return err
			}
			if used {
				return conflict("The term cannot change once anyone has a membership of the type. Make a new type instead.")
			}
		}
		if _, err := q.UpdateType(ctx, membershipsdb.UpdateTypeParams{
			ID: id, NameEn: in.NameEN, NameFr: in.NameFR, TermMonths: nullMonths(in.TermMonths), PriceCents: nullCents(in.PriceCents), Archived: in.Archived,
		}); err != nil {
			return err
		}
		rows, err := q.ListTypes(ctx, membershipsdb.ListTypesParams{Today: m.Tenant.Today(s.now()), ID: uuid.NullUUID{UUID: id, Valid: true}})
		if err != nil {
			return err
		}
		out = typeOf(rows[0])
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "membership_type.updated", EntityType: "membership_type", EntityID: id,
			Metadata: map[string]any{"archived": in.Archived},
		})
	})
	return out, wrap("changing a membership type", err)
}

func validType(in *TypeInput) error {
	for _, n := range []struct {
		field string
		name  **string
	}{{"name_en", &in.NameEN}, {"name_fr", &in.NameFR}} {
		if *n.name == nil {
			continue
		}
		v := strings.TrimSpace(**n.name)
		if v == "" {
			*n.name = nil
			continue
		}
		if utf8.RuneCountInString(v) > MaxNameRunes || strings.ContainsFunc(v, unicode.IsControl) {
			return invalid(n.field, "%s must be one line of at most %d characters.", n.field, MaxNameRunes)
		}
		*n.name = &v
	}
	if in.NameEN == nil && in.NameFR == nil {
		return &InvalidError{Field: "name_en", Required: true, Message: "name_en or name_fr is required."}
	}
	if in.TermMonths != nil {
		ok := false
		for _, t := range Terms {
			ok = ok || *in.TermMonths == t
		}
		if !ok {
			return invalid("term_months", "term_months must be 1, 3, 6, 12 or 24, or null for life.")
		}
	}
	if in.PriceCents != nil && (*in.PriceCents < MinPriceCents || *in.PriceCents > MaxPriceCents) {
		return invalid("price_cents", "price_cents must be from %d to %d.", MinPriceCents, MaxPriceCents)
	}
	return nil
}

// ---- Memberships ----

// List returns one page of memberships, newest first, and the cursor for
// the next, "" on the last.
func (s *Service) List(ctx context.Context, user auth.User, m tenants.Membership, f Filter, cursor string, limit int) ([]Membership, string, error) {
	if err := allowed(m, tenants.MembershipRead); err != nil {
		return nil, "", err
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	today := m.Tenant.Today(s.now())
	var (
		out  []Membership
		next string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := membershipsdb.New(tx)
		if after != uuid.Nil {
			ok, err := q.MembershipExists(ctx, after)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		p := membershipsdb.ListMembershipsParams{
			TypeID: nullID(f.TypeID), PersonID: nullID(f.PersonID), After: after, Today: today, EndingDays: EndingDays,
			PageSize: int32(limit) + 1, //nolint:gosec // at most MaxPageSize+1
		}
		if f.Status != nil {
			st := string(*f.Status)
			p.Status = &st
		}
		rows, err := q.ListMemberships(ctx, p)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out, err = load(ctx, tx, rows, nil, today)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing memberships", err)
	}
	return out, next, nil
}

// Get returns a live membership with its terms.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Membership, error) {
	if err := allowed(m, tenants.MembershipRead); err != nil {
		return Membership{}, err
	}
	var out Membership
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		row, err := membershipsdb.New(tx).GetMembership(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		out, err = loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	return out, wrap("reading a membership", err)
}

// Create makes a person a member of a type, with a first term unless it
// is to be paid later.
func (s *Service) Create(ctx context.Context, user auth.User, m tenants.Membership, in New) (Membership, error) {
	if err := allowed(m, tenants.MembershipWrite); err != nil {
		return Membership{}, err
	}
	today := m.Tenant.Today(s.now())
	if in.PaidBy == "" {
		in.PaidBy = PaidByFree
	}
	if in.PaidBy != PaidLater && !byHand[in.PaidBy] {
		return Membership{}, invalid("paid_by", "paid_by must be cash, cheque, etransfer, other, free or later.")
	}
	if in.PaidBy == PaidLater && (in.StartsOn != nil || in.AmountCents != nil) {
		return Membership{}, invalid("paid_by", "starts_on and amount_cents are not allowed with paid_by later.")
	}
	start := today
	if in.StartsOn != nil {
		start = *in.StartsOn
		if start.Year() < 1900 || start.After(today.AddDate(0, 0, MaxDaysAhead)) {
			return Membership{}, invalid("starts_on", "starts_on must be no more than %d days ahead.", MaxDaysAhead)
		}
	}
	note, err := validPayment(in.PaidBy, in.AmountCents, in.Note)
	if err != nil {
		return Membership{}, err
	}
	var out Membership
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := membershipsdb.New(tx)
		people, err := contacts.Names(ctx, tx, []uuid.UUID{in.PersonID})
		if err != nil {
			return err
		}
		if _, ok := people[in.PersonID]; !ok {
			return invalid("person_id", "person_id must be one of the workspace's people.")
		}
		typ, err := q.GetType(ctx, in.TypeID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && typ.ArchivedAt != nil) {
			return invalid("type_id", "type_id must be a membership type that is not archived.")
		}
		if err != nil {
			return err
		}
		params := membershipsdb.CreateMembershipParams{PersonID: in.PersonID, TypeID: in.TypeID, CreatedBy: uuid.NullUUID{UUID: user.ID, Valid: true}}
		if in.PaidBy != PaidLater {
			params.JoinedOn, params.EndsOn = &start, TermEnd(start, months(typ))
		}
		row, err := q.CreateMembership(ctx, params)
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("The person already has a membership of this type.")
		}
		if err != nil {
			return err
		}
		if in.PaidBy != PaidLater {
			if _, err := q.AddTerm(ctx, membershipsdb.AddTermParams{
				MembershipID: row.ID, StartsOn: start, EndsOn: row.EndsOn, PaidBy: string(in.PaidBy), AmountCents: nullCents(in.AmountCents),
				Note: note, RecordedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
			}); err != nil {
				return err
			}
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "person_membership.started", EntityType: "person_membership", EntityID: row.ID,
			Metadata: map[string]any{"paid_by": in.PaidBy},
		}); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.MembershipStarted, row); err != nil {
			return err
		}
		out, err = loadOne(ctx, tx, row, today)
		return err
	})
	return out, wrap("making a membership", err)
}

// Renew records a renewal by hand: a term of the type's length from the
// day after the current one ends, or from today if it has lapsed or is
// pending.
func (s *Service) Renew(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, r Renewal) (Membership, error) {
	if err := allowed(m, tenants.MembershipWrite); err != nil {
		return Membership{}, err
	}
	if !byHand[r.PaidBy] {
		return Membership{}, invalid("paid_by", "paid_by must be cash, cheque, etransfer, other or free.")
	}
	note, err := validPayment(r.PaidBy, r.AmountCents, r.Note)
	if err != nil {
		return Membership{}, err
	}
	today := m.Tenant.Today(s.now())
	var out Membership
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := membershipsdb.New(tx)
		row, err := q.GetMembershipForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		typ, err := q.GetType(ctx, row.TypeID)
		if err != nil {
			return err
		}
		row, err = addTerm(ctx, q, row, typ, today, termRecord{
			paidBy: r.PaidBy, amount: r.AmountCents, note: note, recordedBy: uuid.NullUUID{UUID: user.ID, Valid: true}, takeBack: true,
		})
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "person_membership.renewed", EntityType: "person_membership", EntityID: id,
			Metadata: map[string]any{"paid_by": r.PaidBy},
		}); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.MembershipRenewed, row); err != nil {
			return err
		}
		out, err = loadOne(ctx, tx, row, today)
		return err
	})
	return out, wrap("renewing a membership", err)
}

// Cancel stops a membership; its terms stay, and the cancellation is
// kept for the person's timeline even if a renewal takes it back. Monthly
// payments asked for it stop too.
func (s *Service) Cancel(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Membership, error) {
	if err := allowed(m, tenants.MembershipWrite); err != nil {
		return Membership{}, err
	}
	var out Membership
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := membershipsdb.New(tx)
		if _, err := q.GetMembershipForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		row, err := q.CancelMembership(ctx, membershipsdb.CancelMembershipParams{ID: id, CancelledBy: uuid.NullUUID{UUID: user.ID, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("The membership is already cancelled.")
		}
		if err != nil {
			return err
		}
		if err := q.RecordCancellation(ctx, membershipsdb.RecordCancellationParams{
			MembershipID: id, CancelledAt: *row.CancelledAt, CancelledBy: row.CancelledBy,
		}); err != nil {
			return err
		}
		if err := s.stopPayments(ctx, tx, m.Tenant.ID, user.ID, id); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "person_membership.cancelled", EntityType: "person_membership", EntityID: id,
		}); err != nil {
			return err
		}
		if err := s.publish(ctx, tx, events.MembershipCancelled, row); err != nil {
			return err
		}
		out, err = loadOne(ctx, tx, row, m.Tenant.Today(s.now()))
		return err
	})
	return out, wrap("cancelling a membership", err)
}

// Delete takes away a membership recorded by mistake, and stops the
// monthly payments asked for it.
func (s *Service) Delete(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.MembershipManage); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if _, err := membershipsdb.New(tx).DeleteMembership(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if err := s.stopPayments(ctx, tx, m.Tenant.ID, user.ID, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "person_membership.deleted", EntityType: "person_membership", EntityID: id,
		})
	})
	return wrap("deleting a membership", err)
}

// RequestPayment makes a payment link for a membership's type's price,
// for the member: monthly for a one-month type, once otherwise. Paying
// it adds a term (OnPaid).
func (s *Service) RequestPayment(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, language string) (payments.Payment, error) {
	if err := allowed(m, tenants.MembershipWrite, tenants.PaymentRequest); err != nil {
		return payments.Payment{}, err
	}
	if language == "" {
		language = "en"
	}
	var in payments.PaymentInput
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := membershipsdb.New(tx)
		row, err := q.GetMembership(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		typ, err := q.GetType(ctx, row.TypeID)
		if err != nil {
			return err
		}
		if !typ.PriceCents.Valid {
			return conflict("The membership's type is free.")
		}
		if !typ.TermMonths.Valid && row.JoinedOn != nil {
			return conflict("The membership is for life.")
		}
		kind := payments.OneOff
		if isMonthly(typ.TermMonths) {
			kind = payments.Monthly
		}
		person := row.PersonID
		in = payments.PaymentInput{
			AmountCents: typ.PriceCents.Int64, Kind: kind, Description: describe(typ, language), PersonID: &person,
			Language: language, Purpose: &payments.Purpose{Kind: payments.PurposeMembership, ID: row.ID},
		}
		return nil
	})
	if err != nil {
		return payments.Payment{}, wrap("asking for a membership's payment", err)
	}
	return s.payments.CreatePayment(ctx, user, m, in)
}

// describe is what the payer sees on Writ's pay page and Helcim's
// receipt: the type's name in their language, or the other one.
func describe(t membershipsdb.MembershipType, language string) string {
	label := "Membership: "
	if language == "fr" {
		label = "Adhésion : "
	}
	return label + typeName(t.NameEn, t.NameFr, language)
}

// typeName is a type's name in a language, or in the other when it has
// none in that one (a type has at least one).
func typeName(en, fr *string, language string) string {
	own, other := en, fr
	if language == "fr" {
		own, other = fr, en
	}
	switch {
	case own != nil:
		return *own
	case other != nil:
		return *other
	}
	return ""
}

// termRecord is how a term was paid, for addTerm.
type termRecord struct {
	paidBy     PaidBy
	payment    uuid.NullUUID
	amount     *int64
	note       string
	recordedBy uuid.NullUUID
	// months overrides the type's term (a monthly payment is one month).
	months *int
	// takeBack takes back a cancellation: a renewal by hand or a payment
	// asked for once does, a later month Helcim takes does not.
	takeBack bool
}

// addTerm adds a term after the current one, or from today if the
// membership has lapsed or is pending, and takes back a cancellation if
// r says so. A membership for life takes no second term.
func addTerm(ctx context.Context, q *membershipsdb.Queries, row membershipsdb.PersonMembership, typ membershipsdb.MembershipType,
	today time.Time, r termRecord) (membershipsdb.PersonMembership, error) {
	length := months(typ)
	if r.months != nil {
		length = r.months
	}
	if row.JoinedOn != nil && row.EndsOn == nil {
		return row, conflict("The membership is for life.")
	}
	start := today
	if row.EndsOn != nil && !row.EndsOn.Before(today) {
		start = row.EndsOn.AddDate(0, 0, 1)
	}
	end := TermEnd(start, length)
	if _, err := q.AddTerm(ctx, membershipsdb.AddTermParams{
		MembershipID: row.ID, StartsOn: start, EndsOn: end, PaidBy: string(r.paidBy), PaymentID: r.payment, AmountCents: nullCents(r.amount),
		Note: r.note, RecordedBy: r.recordedBy,
	}); err != nil {
		return row, err
	}
	joined := row.JoinedOn
	if joined == nil {
		joined = &start
	}
	return q.SetMembershipDays(ctx, membershipsdb.SetMembershipDaysParams{ID: row.ID, JoinedOn: joined, EndsOn: end, TakeBack: r.takeBack})
}

func validPayment(paidBy PaidBy, amount *int64, note string) (string, error) {
	if amount != nil && (*amount < 1 || *amount > MaxAmountCents) {
		return "", invalid("amount_cents", "amount_cents must be from 1 to %d.", MaxAmountCents)
	}
	if amount != nil && paidBy == PaidByFree {
		return "", invalid("amount_cents", "amount_cents is not allowed with paid_by free.")
	}
	note = strings.TrimSpace(note)
	bad := func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }
	if utf8.RuneCountInString(note) > MaxNoteRunes || !utf8.ValidString(note) || strings.ContainsFunc(note, bad) {
		return "", invalid("note", "note must be text of at most %d characters.", MaxNoteRunes)
	}
	return note, nil
}

func (s *Service) publish(ctx context.Context, tx pgx.Tx, t events.Type, row membershipsdb.PersonMembership) error {
	e := events.About(t, row.PersonID)
	e.Data = map[string]string{"membership_id": row.ID.String(), "type_id": row.TypeID.String()}
	return events.Publish(ctx, s.events, tx, e)
}

func months(t membershipsdb.MembershipType) *int {
	if !t.TermMonths.Valid {
		return nil
	}
	n := int(t.TermMonths.Int16)
	return &n
}

// typeOf is a type as ListTypes reads it, with its members counted.
func typeOf(r membershipsdb.ListTypesRow) Type {
	return toType(membershipsdb.MembershipType{
		ID: r.ID, NameEn: r.NameEn, NameFr: r.NameFr, TermMonths: r.TermMonths, PriceCents: r.PriceCents,
		ArchivedAt: r.ArchivedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, int(r.Members))
}

func toType(r membershipsdb.MembershipType, members int) Type {
	out := Type{
		ID: r.ID, NameEN: r.NameEn, NameFR: r.NameFr, TermMonths: months(r), Archived: r.ArchivedAt != nil, Members: members,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.PriceCents.Valid {
		p := r.PriceCents.Int64
		out.PriceCents = &p
	}
	return out
}

// loadOne is load for a single membership, with its terms and whether
// monthly payments still pay for it.
func loadOne(ctx context.Context, tx pgx.Tx, row membershipsdb.PersonMembership, today time.Time) (Membership, error) {
	terms, err := membershipsdb.New(tx).ListTerms(ctx, row.ID)
	if err != nil {
		return Membership{}, err
	}
	out, err := load(ctx, tx, []membershipsdb.PersonMembership{row}, terms, today)
	if err != nil {
		return Membership{}, err
	}
	monthly, err := payments.PurposeHasActiveSubscription(ctx, tx, payments.Purpose{Kind: payments.PurposeMembership, ID: row.ID})
	if err != nil {
		return Membership{}, err
	}
	out[0].MonthlyPayments = &monthly
	return out[0], nil
}

// load fills in the people and teammates of memberships, and the terms
// given (those of a single membership).
func load(ctx context.Context, tx pgx.Tx, rows []membershipsdb.PersonMembership, terms []membershipsdb.MembershipTerm, today time.Time) ([]Membership, error) {
	people := make([]uuid.UUID, 0, len(rows))
	var users []uuid.UUID
	for _, r := range rows {
		people = append(people, r.PersonID)
		if r.CancelledBy.Valid {
			users = append(users, r.CancelledBy.UUID)
		}
	}
	for _, t := range terms {
		if t.RecordedBy.Valid {
			users = append(users, t.RecordedBy.UUID)
		}
	}
	names, err := contacts.Names(ctx, tx, people)
	if err != nil {
		return nil, err
	}
	monthly, err := monthlyTypes(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	team, err := auth.People(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	mate := func(id uuid.NullUUID) *Teammate {
		if !id.Valid {
			return nil
		}
		return &Teammate{ID: id.UUID, DisplayName: team[id.UUID].DisplayName}
	}
	out := make([]Membership, len(rows))
	for i, r := range rows {
		p := Person{ID: r.PersonID, Deleted: true}
		if n, ok := names[r.PersonID]; ok {
			p.FirstName, p.LastName, p.Deleted = n.FirstName, n.LastName, false
		}
		out[i] = Membership{
			ID: r.ID, Person: p, TypeID: r.TypeID, Status: StatusOn(r.JoinedOn, r.EndsOn, r.CancelledAt, monthly[r.TypeID], today),
			JoinedOn: r.JoinedOn, EndsOn: r.EndsOn, CancelledAt: r.CancelledAt, CancelledBy: mate(r.CancelledBy),
			Terms: []Term{}, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
	}
	if len(out) == 1 {
		for _, t := range terms {
			term := Term{
				ID: t.ID, StartsOn: t.StartsOn, EndsOn: t.EndsOn, PaidBy: PaidBy(t.PaidBy), Note: t.Note, RecordedBy: mate(t.RecordedBy),
				CreatedAt: t.CreatedAt,
			}
			if t.PaymentID.Valid {
				id := t.PaymentID.UUID
				term.PaymentID = &id
			}
			if t.AmountCents.Valid {
				a := t.AmountCents.Int64
				term.AmountCents = &a
			}
			out[0].Terms = append(out[0].Terms, term)
		}
	}
	return out, nil
}

// monthlyTypes says which of the memberships' types have a one-month term.
func monthlyTypes(ctx context.Context, tx pgx.Tx, rows []membershipsdb.PersonMembership) (map[uuid.UUID]bool, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	seen := map[uuid.UUID]bool{}
	for _, r := range rows {
		if !seen[r.TypeID] {
			seen[r.TypeID] = true
			ids = append(ids, r.TypeID)
		}
	}
	out := make(map[uuid.UUID]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	terms, err := membershipsdb.New(tx).TermsOfTypes(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, t := range terms {
		out[t.ID] = isMonthly(t.TermMonths)
	}
	return out, nil
}

// isMonthly says whether a type's term is one month.
func isMonthly(term pgtype.Int2) bool {
	return term.Valid && term.Int16 == 1
}

func nullMonths(v *int) pgtype.Int2 {
	if v == nil {
		return pgtype.Int2{}
	}
	return pgtype.Int2{Int16: int16(*v), Valid: true} //nolint:gosec // checked against Terms
}

func nullCents(v *int64) pgtype.Int8 {
	if v == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *v, Valid: true}
}

func nullID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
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
	var con *ConflictError
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) || errors.Is(err, ErrInvalidCursor) ||
		errors.As(err, &inv) || errors.As(err, &con) {
		return err
	}
	return fmt.Errorf("memberships: %s: %w", doing, err)
}
