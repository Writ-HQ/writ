package memberships

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/memberships/membershipsdb"
)

// TimelineKind is what happened to a membership, on a person's timeline.
type TimelineKind string

// The kinds of a TimelineEntry.
const (
	// Started is the first term recorded.
	Started TimelineKind = "started"
	// Renewed is any term recorded after the first.
	Renewed TimelineKind = "renewed"
	// CancelledNow is a cancellation, kept even if a renewal took it back.
	CancelledNow TimelineKind = "cancelled"
)

// TimelineEntry is a membership's term recorded, or its cancellation, on
// a person's timeline (decision 0054).
type TimelineEntry struct {
	// ID is the term's or the cancellation's.
	ID           uuid.UUID
	MembershipID uuid.UUID
	TypeID       uuid.UUID
	// NameEN and NameFR are the type's names; at least one is set.
	NameEN, NameFR *string
	Kind           TimelineKind
	// StartsOn, EndsOn and PaidBy are the term's; nil for a cancellation
	// (EndsOn is nil for life too).
	StartsOn, EndsOn *time.Time
	PaidBy           *PaidBy
	Actor            *Teammate
	At               time.Time
}

// Timeline returns the terms and every cancellation of a person's live
// memberships, newest first, before (beforeAt, beforeID) when beforeAt is
// set. Run inside a transaction for the tenant.
func Timeline(ctx context.Context, tx pgx.Tx, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]TimelineEntry, error) {
	rows, err := membershipsdb.New(tx).ListTimelineMemberships(ctx, membershipsdb.ListTimelineMembershipsParams{
		PersonID: personID, BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, r := range rows {
		if r.ActorID.Valid {
			ids = append(ids, r.ActorID.UUID)
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]TimelineEntry, len(rows))
	for i, r := range rows {
		e := TimelineEntry{
			ID: r.ID, MembershipID: r.MembershipID, TypeID: r.TypeID, NameEN: r.NameEn, NameFR: r.NameFr, Kind: TimelineKind(r.Kind),
			StartsOn: r.StartsOn, EndsOn: r.EndsOn, At: r.At,
		}
		if r.PaidBy != nil {
			p := PaidBy(*r.PaidBy)
			e.PaidBy = &p
		}
		if r.ActorID.Valid {
			e.Actor = &Teammate{ID: r.ActorID.UUID, DisplayName: team[r.ActorID.UUID].DisplayName}
		}
		out[i] = e
	}
	return out, nil
}

// TimelineAt returns when an item of the person's membership timeline
// happened; ok is false when there is none.
func TimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = membershipsdb.New(tx).TimelineMembershipAt(ctx, membershipsdb.TimelineMembershipAtParams{ID: id, PersonID: personID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// Exported is a membership as an export writes it (decision 0020).
type Exported struct {
	// NameEN and NameFR are the type's names; at least one is set.
	NameEN, NameFR *string
	Status         Status
	// EndsOn is its last day; nil for life or while pending.
	EndsOn *time.Time
}

// Name is the type's name in a language, or the other's.
func (e Exported) Name(language string) string { return typeName(e.NameEN, e.NameFR, language) }

// ExportedOf returns the live memberships of some people, by person, with
// their status on a day of the tenant's clock. Run inside a transaction
// for the tenant.
func ExportedOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID, today time.Time) (map[uuid.UUID][]Exported, error) {
	out := map[uuid.UUID][]Exported{}
	if len(personIDs) == 0 {
		return out, nil
	}
	rows, err := membershipsdb.New(tx).ExportedMemberships(ctx, personIDs)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.PersonID] = append(out[r.PersonID], Exported{
			NameEN: r.NameEn, NameFR: r.NameFr, EndsOn: r.EndsOn,
			Status: StatusOn(r.JoinedOn, r.EndsOn, r.CancelledAt, isMonthly(r.TermMonths), today),
		})
	}
	return out, nil
}
