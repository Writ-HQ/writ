package memberships

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/events"
	"github.com/Writ-HQ/writ/api/internal/memberships/membershipsdb"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// A cursor is the id of the last membership on the previous page, encoded
// so that clients treat it as opaque.
func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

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

// OnPaid adds a term to the membership a payment was asked for, inside
// the transaction that records the payment (a payments.PaidHook): one
// month for a monthly payment, the type's term otherwise. A payment adds
// at most one term, so an event worked twice changes nothing. A payment
// asked once, or the first of a monthly one, takes back a cancellation;
// a later monthly payment does not, so cancelling stays cancelled. If the
// membership was deleted since (or merged into another), the term goes
// to the person's live membership of the same type, or a new one: a
// payment is never lost. A membership for life that already has its term
// is left as it is.
func (s *Service) OnPaid(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, p payments.PaidPayment) error {
	if p.Purpose.Kind != payments.PurposeMembership {
		return nil
	}
	q := membershipsdb.New(tx)
	row, err := paidMembership(ctx, q, p.Purpose.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	typ, err := q.GetType(ctx, row.TypeID)
	if err != nil {
		return err
	}
	loc, err := tenants.LocationOf(ctx, tx)
	if err != nil {
		return err
	}
	y, mo, d := s.now().In(loc).Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
	r := termRecord{paidBy: PaidByPayment, payment: uuid.NullUUID{UUID: p.PaymentID, Valid: true}, amount: &p.AmountCents, takeBack: !p.Renewal}
	if p.Kind == payments.Monthly {
		one := 1
		r.months = &one
	}
	started := row.JoinedOn == nil
	terms, err := q.ListTerms(ctx, row.ID)
	if err != nil {
		return err
	}
	for _, t := range terms {
		if t.PaymentID.Valid && t.PaymentID.UUID == p.PaymentID {
			return nil
		}
	}
	row, err = addTerm(ctx, q, row, typ, today, r)
	var con *ConflictError
	if errors.As(err, &con) {
		return nil
	}
	if err != nil {
		return err
	}
	action, event := "person_membership.renewed", events.MembershipRenewed
	if started {
		action, event = "person_membership.started", events.MembershipStarted
	}
	if err := audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, Action: action, EntityType: "person_membership", EntityID: row.ID,
		Metadata: map[string]any{"paid_by": PaidByPayment, "payment_id": p.PaymentID.String()},
	}); err != nil {
		return err
	}
	return s.publish(ctx, tx, event, row)
}

// paidMembership is the live membership a payment pays for, locked: the
// one it was asked for, or if that was deleted, the person's live one of
// the same type, made (pending) if there is none. pgx.ErrNoRows if the
// membership was purged.
func paidMembership(ctx context.Context, q *membershipsdb.Queries, id uuid.UUID) (membershipsdb.PersonMembership, error) {
	row, err := q.GetMembershipForUpdate(ctx, id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return row, err
	}
	gone, err := q.GetAnyMembership(ctx, id)
	if err != nil {
		return gone, err
	}
	row, err = q.LiveMembershipOfForUpdate(ctx, membershipsdb.LiveMembershipOfForUpdateParams{PersonID: gone.PersonID, TypeID: gone.TypeID})
	if !errors.Is(err, pgx.ErrNoRows) {
		return row, err
	}
	return q.CreateMembership(ctx, membershipsdb.CreateMembershipParams{PersonID: gone.PersonID, TypeID: gone.TypeID})
}

// MovePersonMemberships moves the memberships of one person to another,
// inside tx, when the contacts module merges the two (a
// contacts.MergeHook). Where both have a membership of the same type,
// the kept one takes the other's terms, cancellations and payment links: it began on the earlier day,
// ends on the later (never, if either is for life), and is cancelled
// only if both were. The other is deleted.
func MovePersonMemberships(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	q := membershipsdb.New(tx)
	kept, err := q.MembershipsOfPersonForUpdate(ctx, to)
	if err != nil {
		return err
	}
	moving, err := q.MembershipsOfPersonForUpdate(ctx, from)
	if err != nil {
		return err
	}
	byType := make(map[uuid.UUID]membershipsdb.PersonMembership, len(kept))
	for _, k := range kept {
		byType[k.TypeID] = k
	}
	for _, m := range moving {
		k, ok := byType[m.TypeID]
		if !ok {
			if err := q.MoveMembership(ctx, membershipsdb.MoveMembershipParams{PersonID: to, ID: m.ID}); err != nil {
				return err
			}
			continue
		}
		if err := q.MoveTerms(ctx, membershipsdb.MoveTermsParams{ToMembership: k.ID, FromMembership: m.ID}); err != nil {
			return err
		}
		if err := q.MoveCancellations(ctx, membershipsdb.MoveCancellationsParams{ToMembership: k.ID, FromMembership: m.ID}); err != nil {
			return err
		}
		if err := q.SetMergedMembership(ctx, mergedDays(k, m)); err != nil {
			return err
		}
		if err := payments.MovePurpose(ctx, tx, payments.PurposeMembership, m.ID, k.ID); err != nil {
			return err
		}
		if _, err := q.DeleteMembership(ctx, m.ID); err != nil {
			return err
		}
	}
	return q.MoveDeletedMemberships(ctx, membershipsdb.MoveDeletedMembershipsParams{ToPerson: to, FromPerson: from})
}

// mergedDays is the kept membership k with the days of m added.
func mergedDays(k, m membershipsdb.PersonMembership) membershipsdb.SetMergedMembershipParams {
	out := membershipsdb.SetMergedMembershipParams{ID: k.ID, JoinedOn: k.JoinedOn, EndsOn: k.EndsOn, CancelledAt: k.CancelledAt, CancelledBy: k.CancelledBy}
	if m.JoinedOn != nil && (out.JoinedOn == nil || m.JoinedOn.Before(*out.JoinedOn)) {
		out.JoinedOn = m.JoinedOn
	}
	switch {
	case k.JoinedOn == nil:
		// Pending: m's end, whatever it is.
		out.EndsOn = m.EndsOn
	case m.JoinedOn == nil:
		// m is pending: k's end.
	case k.EndsOn == nil || m.EndsOn == nil:
		out.EndsOn = nil
	case m.EndsOn.After(*k.EndsOn):
		out.EndsOn = m.EndsOn
	}
	if m.CancelledAt == nil {
		out.CancelledAt, out.CancelledBy = nil, uuid.NullUUID{}
	} else if out.CancelledAt != nil && m.CancelledAt.After(*out.CancelledAt) {
		out.CancelledAt, out.CancelledBy = m.CancelledAt, m.CancelledBy
	}
	return out
}

// PurgeMembershipsOf deletes for good the memberships of the people and
// their terms and cancellations. Only the purge tool calls it, inside
// database.WithPurge, before the people go.
func PurgeMembershipsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	q := membershipsdb.New(tx)
	if _, err := q.PurgeCancellationsOfPeople(ctx, personIDs); err != nil {
		return 0, err
	}
	if _, err := q.PurgeTermsOfPeople(ctx, personIDs); err != nil {
		return 0, err
	}
	return q.PurgeMembershipsOfPeople(ctx, personIDs)
}

// PurgeDeletedMemberships deletes for good the memberships deleted before
// a time, and their terms and cancellations. Only the purge tool calls it, inside
// database.WithPurge.
func PurgeDeletedMemberships(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	q := membershipsdb.New(tx)
	if _, err := q.PurgeCancellationsDeletedBefore(ctx, &before); err != nil {
		return 0, err
	}
	if _, err := q.PurgeTermsDeletedBefore(ctx, &before); err != nil {
		return 0, err
	}
	return q.PurgeMembershipsDeletedBefore(ctx, &before)
}

// ReminderDays is how many days before its last day a member is reminded
// that their membership ends: a month before, and on the day.
var ReminderDays = []int{EndingDays, 0}

// occasion is what makes a reminder sent at most once: the membership,
// the last day it is about, and which reminder.
func occasion(id uuid.UUID, endsOn time.Time, daysLeft int) string {
	return "membership:" + id.String() + ":" + endsOn.Format(time.DateOnly) + ":" + strconv.Itoa(daysLeft)
}

// RemindersOn are the reminders due on a day of the tenant's clock: live
// memberships, not cancelled and not of a one-month type, whose last day
// is ReminderDays away. Run inside a transaction for the tenant; the
// worker passes it to messaging.AutomaticDailyWorker.
func RemindersOn(ctx context.Context, tx pgx.Tx, today time.Time) ([]messaging.MembershipReminder, error) {
	days := make([]time.Time, len(ReminderDays))
	left := make(map[time.Time]int, len(ReminderDays))
	for i, n := range ReminderDays {
		days[i] = today.AddDate(0, 0, n)
		left[days[i]] = n
	}
	rows, err := membershipsdb.New(tx).EndingOn(ctx, days)
	if err != nil {
		return nil, err
	}
	out := make([]messaging.MembershipReminder, 0, len(rows))
	for _, r := range rows {
		if r.EndsOn == nil {
			continue
		}
		end := time.Date(r.EndsOn.Year(), r.EndsOn.Month(), r.EndsOn.Day(), 0, 0, 0, 0, time.UTC)
		out = append(out, messaging.MembershipReminder{
			PersonID: r.PersonID, NameEN: typeName(r.NameEn, r.NameFr, "en"), NameFR: typeName(r.NameEn, r.NameFr, "fr"),
			EndsOn: end, Occasion: occasion(r.ID, end, left[end]),
		})
	}
	return out, nil
}

// Counts are how many memberships end within EndingDays, and how many
// ended within the last EndingDays, on a day: what Today shows.
type Counts struct {
	Ending, Lapsed int64
}

// CountsOn counts memberships ending and lapsed, not cancelled, on a day
// of the tenant's clock. Run inside a transaction for the tenant.
func CountsOn(ctx context.Context, tx pgx.Tx, today time.Time) (Counts, error) {
	row, err := membershipsdb.New(tx).CountEndingAndLapsed(ctx, membershipsdb.CountEndingAndLapsedParams{Today: today, EndingDays: EndingDays})
	if err != nil {
		return Counts{}, err
	}
	return Counts{Ending: row.Ending, Lapsed: row.Lapsed}, nil
}
