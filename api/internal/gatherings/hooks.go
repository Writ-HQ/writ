package gatherings

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/gatherings/gatheringsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// along is how far an answer has gone: of two answers by one person to
// one event, a merge keeps the one further along.
var along = map[Status]int{Waitlisted: 1, Going: 2, NoShow: 3, Attended: 4}

// MovePersonEvents moves one person's answers to another, inside tx,
// when the contacts module merges the two (a contacts.MergeHook). Where
// both answered the same event, the answer further along stays and the
// other is cancelled; a place that frees goes to the waitlist.
func (s *Service) MovePersonEvents(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	q := gatheringsdb.New(tx)
	keeping, err := q.RsvpsOfPersonForUpdate(ctx, someone(to))
	if err != nil {
		return err
	}
	live := map[uuid.UUID]gatheringsdb.EventRsvp{}
	for _, r := range keeping {
		if along[Status(r.Status)] > 0 {
			live[r.EventID] = r
		}
	}
	moving, err := q.RsvpsOfPersonForUpdate(ctx, someone(from))
	if err != nil {
		return err
	}
	freed := map[uuid.UUID]bool{}
	for _, r := range moving {
		cancel := false
		if other, ok := live[r.EventID]; ok && along[Status(r.Status)] > 0 {
			if along[Status(r.Status)] > along[Status(other.Status)] {
				if err := q.MoveRsvp(ctx, gatheringsdb.MoveRsvpParams{ID: other.ID, PersonID: someone(to), Cancel: true}); err != nil {
					return err
				}
				freed[r.EventID] = freed[r.EventID] || Status(other.Status).takesPlace()
				live[r.EventID] = r
			} else {
				cancel = true
				freed[r.EventID] = freed[r.EventID] || Status(r.Status).takesPlace()
			}
		} else if along[Status(r.Status)] > 0 {
			live[r.EventID] = r
		}
		if err := q.MoveRsvp(ctx, gatheringsdb.MoveRsvpParams{ID: r.ID, PersonID: someone(to), Cancel: cancel}); err != nil {
			return err
		}
	}
	for eventID, ok := range freed {
		if !ok {
			continue
		}
		if _, err := q.GetEventForUpdate(ctx, eventID); errors.Is(err, pgx.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		if err := s.fillFromWaitlist(ctx, tx, eventID); err != nil {
			return err
		}
	}
	return nil
}

// PersonEvent is one of a person's answers, with its event.
type PersonEvent struct {
	// ID is the answer's.
	ID               uuid.UUID
	EventID          uuid.UUID
	TitleEN, TitleFR *string
	StartsAt, EndsAt time.Time
	Status           Status
	Source           Source
	EventCancelled   bool
	EventDeleted     bool
	CreatedAt        time.Time
}

// PersonEvents returns one page of a person's answers, latest event
// first, and the cursor for the next page ("" for the last). Pending
// requests, which are not yet anyone's, are not among them.
func (s *Service) PersonEvents(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, cursor string, limit int) ([]PersonEvent, string, error) {
	if err := allowed(m, tenants.EventRead); err != nil {
		return nil, "", err
	}
	if !m.Role.Can(tenants.PersonRead) {
		return nil, "", ErrForbidden
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 || limit > MaxPageSize {
		limit = DefaultPageSize
	}
	var out []PersonEvent
	var next string
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		var beforeAt *time.Time
		if after != uuid.Nil {
			at, err := q.PersonEventAt(ctx, gatheringsdb.PersonEventAtParams{ID: after, PersonID: someone(personID)})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCursor
			}
			if err != nil {
				return err
			}
			beforeAt = &at
		}
		rows, err := q.PersonEvents(ctx, gatheringsdb.PersonEventsParams{
			PersonID: someone(personID), BeforeAt: beforeAt, BeforeID: after, PageSize: int32(limit + 1), //nolint:gosec // a page size
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		out = make([]PersonEvent, len(rows))
		for i, r := range rows {
			out[i] = PersonEvent{
				ID: r.ID, EventID: r.EventID, TitleEN: r.TitleEn, TitleFR: r.TitleFr, StartsAt: r.StartsAt, EndsAt: r.EndsAt,
				Status: Status(r.Status), Source: Source(r.Source), EventCancelled: r.EventCancelled, EventDeleted: r.EventDeleted,
				CreatedAt: r.CreatedAt,
			}
		}
		return nil
	})
	return out, next, wrap("listing a person's events", err)
}

// TimelineEntry is an event a person answered, on their timeline
// (decision 0054), at when they answered.
type TimelineEntry struct {
	// ID is the answer's.
	ID               uuid.UUID
	EventID          uuid.UUID
	TitleEN, TitleFR *string
	StartsAt         time.Time
	Status           Status
	At               time.Time
}

// Timeline returns the events a person answered, newest answer first,
// before (beforeAt, beforeID) when beforeAt is set. Run inside a
// transaction for the tenant.
func Timeline(ctx context.Context, tx pgx.Tx, personID uuid.UUID, beforeAt *time.Time, beforeID uuid.UUID, limit int) ([]TimelineEntry, error) {
	rows, err := gatheringsdb.New(tx).Timeline(ctx, gatheringsdb.TimelineParams{
		PersonID: someone(personID), BeforeAt: beforeAt, BeforeID: beforeID, PageSize: int32(limit), //nolint:gosec // a page size
	})
	out := make([]TimelineEntry, len(rows))
	for i, r := range rows {
		out[i] = TimelineEntry{ID: r.ID, EventID: r.EventID, TitleEN: r.TitleEn, TitleFR: r.TitleFr, StartsAt: r.StartsAt, Status: Status(r.Status), At: r.At}
	}
	return out, err
}

// TimelineAt returns when an answer on a person's timeline was given; ok
// is false for one that is not there.
func TimelineAt(ctx context.Context, tx pgx.Tx, personID, id uuid.UUID) (at time.Time, ok bool, err error) {
	at, err = gatheringsdb.New(tx).TimelineAt(ctx, gatheringsdb.TimelineAtParams{ID: id, PersonID: someone(personID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return at, err == nil, err
}

// The functions below are for package purge (decision 0021), inside
// database.WithPurge.

// PurgeEventsOf deletes for good the people's answers to events, before
// the people go. It returns how many went.
func PurgeEventsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	return gatheringsdb.New(tx).PurgeRsvpsOfPeople(ctx, personIDs)
}

// PurgeEventsRetention deletes for good the requests never confirmed
// whose link ran out before now (what strangers typed), and events
// deleted before deleted, with their answers. It returns how many events
// and answers went.
func PurgeEventsRetention(ctx context.Context, tx pgx.Tx, deleted, now time.Time) (int64, error) {
	q := gatheringsdb.New(tx)
	pending, err := q.PurgeExpiredPending(ctx, &now)
	if err != nil {
		return 0, err
	}
	answers, err := q.PurgeRsvpsOfDeletedEvents(ctx, &deleted)
	if err != nil {
		return 0, err
	}
	gone, err := q.PurgeDeletedEvents(ctx, &deleted)
	if err != nil {
		return 0, err
	}
	return pending + answers + gone, nil
}
