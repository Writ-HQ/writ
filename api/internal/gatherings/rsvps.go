package gatherings

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/gatherings/gatheringsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Status is where an answer to an event stands.
type Status string

// The statuses the team sees and sets. An answer from an event's page is
// pending until its link is followed, and is not listed.
const (
	Going      Status = "going"
	Waitlisted Status = "waitlisted"
	Cancelled  Status = "cancelled"
	Attended   Status = "attended"
	NoShow     Status = "no_show"
	pending    Status = "pending"
)

// takesPlace says whether an answer with the status holds a place.
func (st Status) takesPlace() bool { return st == Going || st == Attended || st == NoShow }

// Source says who added an answer.
type Source string

// The sources of an answer.
const (
	ByTeam   Source = "team"
	ByPublic Source = "public"
)

// Person is who answered. A deleted person has no names.
type Person struct {
	ID                  uuid.UUID
	FirstName, LastName string
	Deleted             bool
}

// RSVP is someone's answer to an event.
type RSVP struct {
	ID              uuid.UUID
	EventID         uuid.UUID
	Person          Person
	Status          Status
	Source          Source
	AddedBy         *Teammate
	StatusChangedBy *Teammate
	StatusChangedAt *time.Time
	PromotedAt      *time.Time
	CreatedAt       time.Time
}

// ListRSVPs returns everyone who answered an event, cancelled ones too:
// those with a place in the order they answered, then the waitlist in
// its order.
func (s *Service) ListRSVPs(ctx context.Context, user auth.User, m tenants.Membership, eventID uuid.UUID) ([]RSVP, error) {
	if err := allowed(m, tenants.EventRead); err != nil {
		return nil, err
	}
	var out []RSVP
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		if _, err := q.GetEvent(ctx, eventID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListRsvps(ctx, eventID)
		if err != nil {
			return err
		}
		out, err = loadRSVPs(ctx, tx, rows)
		return err
	})
	return out, wrap("listing an event's answers", err)
}

// CreateRSVP puts one of the workspace's people on an event: going if a
// place is left, otherwise on the waitlist if waitlist is true, or
// ErrFull.
func (s *Service) CreateRSVP(ctx context.Context, user auth.User, m tenants.Membership, eventID, personID uuid.UUID, waitlist bool) (RSVP, error) {
	if err := allowed(m, tenants.EventWrite); err != nil {
		return RSVP{}, err
	}
	var out RSVP
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		event, err := lockEvent(ctx, q, eventID)
		if err != nil {
			return err
		}
		if event.CancelledAt != nil {
			return conflict("The event is cancelled.")
		}
		if !event.EndsAt.After(s.now()) {
			return conflict("The event is over.")
		}
		people, err := contacts.Names(ctx, tx, []uuid.UUID{personID})
		if err != nil {
			return err
		}
		if _, ok := people[personID]; !ok {
			return invalid("person_id", "person_id must be one of the workspace's people.")
		}
		status := Going
		if event.full() {
			if !waitlist {
				return ErrFull
			}
			status = Waitlisted
		}
		row, err := q.CreateTeamRsvp(ctx, gatheringsdb.CreateTeamRsvpParams{
			EventID: eventID, PersonID: someone(personID), Status: string(status), AddedBy: someone(user.ID),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("The person has already answered.")
		}
		if err != nil {
			return err
		}
		got, err := loadRSVPs(ctx, tx, []gatheringsdb.EventRsvp{row})
		if err != nil {
			return err
		}
		out = got[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "event_rsvp.created", EntityType: "event_rsvp", EntityID: row.ID,
			Metadata: map[string]any{"event_id": eventID, "status": status},
		})
	})
	return out, wrap("adding someone to an event", err)
}

// UpdateRSVP checks someone in, marks them a no-show, cancels their
// answer, or moves them on or off the waitlist. A place given up goes to
// the first on the waitlist.
func (s *Service) UpdateRSVP(ctx context.Context, user auth.User, m tenants.Membership, eventID, id uuid.UUID, to Status) (RSVP, error) {
	if err := allowed(m, tenants.EventWrite); err != nil {
		return RSVP{}, err
	}
	switch to {
	case Going, Waitlisted, Cancelled, Attended, NoShow:
	default:
		return RSVP{}, invalid("status", "status must be going, waitlisted, cancelled, attended or no_show.")
	}
	var out RSVP
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		event, err := lockEvent(ctx, q, eventID)
		if err != nil {
			return err
		}
		row, err := q.GetRsvpForUpdate(ctx, gatheringsdb.GetRsvpForUpdateParams{ID: id, EventID: eventID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		from := Status(row.Status)
		if from != to {
			if err := s.checkChange(ctx, q, event, row, to); err != nil {
				return err
			}
			row, err = q.SetRsvpStatus(ctx, gatheringsdb.SetRsvpStatusParams{ID: id, Status: string(to), ChangedBy: someone(user.ID)})
			if err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "event_rsvp.status_changed", EntityType: "event_rsvp", EntityID: id,
				Metadata: map[string]any{"event_id": eventID, "from": from, "to": to},
			}); err != nil {
				return err
			}
			if from.takesPlace() && !to.takesPlace() {
				if err := s.fillFromWaitlist(ctx, tx, eventID); err != nil {
					return err
				}
				if row, err = q.GetAnyRsvp(ctx, id); err != nil {
					return err
				}
			}
		}
		got, err := loadRSVPs(ctx, tx, []gatheringsdb.EventRsvp{row})
		if err != nil {
			return err
		}
		out = got[0]
		return nil
	})
	return out, wrap("changing an answer", err)
}

// checkChange says whether an answer may move from where it is to to.
func (s *Service) checkChange(ctx context.Context, q *gatheringsdb.Queries, event lockedEvent, row gatheringsdb.EventRsvp, to Status) error {
	from := Status(row.Status)
	if (to == Attended || to == NoShow) && event.StartsAt.After(s.now()) {
		return conflict("The event has not started yet.")
	}
	if event.CancelledAt != nil && (to == Going || to == Waitlisted) {
		return conflict("The event is cancelled.")
	}
	// A cancelled answer taken up again needs the person not to have
	// answered since.
	if from == Cancelled {
		_, err := q.PersonAnswer(ctx, gatheringsdb.PersonAnswerParams{EventID: event.ID, PersonID: row.PersonID})
		if err == nil {
			return conflict("The person has answered again since.")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	// Going needs a free place. Checking in at the door does not: the
	// page has stopped taking answers by then.
	if to == Going && !from.takesPlace() && event.full() {
		return ErrFull
	}
	return nil
}

// fillFromWaitlist gives the places left at an event to its waitlist, in
// order, and queues an email to each person moved. An event cancelled or
// started gives none. The event must be locked.
func (s *Service) fillFromWaitlist(ctx context.Context, tx pgx.Tx, eventID uuid.UUID) error {
	q := gatheringsdb.New(tx)
	for {
		row, err := q.GetEvent(ctx, eventID)
		if err != nil {
			return err
		}
		if row.CancelledAt != nil || !row.StartsAt.After(s.now()) {
			return nil
		}
		if c := capacityFrom(row.Capacity); c != nil && int(row.Going) >= *c {
			return nil
		}
		next, err := q.FirstWaitlisted(ctx, eventID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.Promote(ctx, next.ID); err != nil {
			return err
		}
		if s.mailOn {
			if _, err := s.inserter.InsertTx(ctx, tx, NoticeArgs{TenantID: row.TenantID, RSVPID: next.ID, About: NoticePromoted}, nil); err != nil {
				return err
			}
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: row.TenantID, Action: "event_rsvp.promoted", EntityType: "event_rsvp", EntityID: next.ID,
			Metadata: map[string]any{"event_id": eventID},
		}); err != nil {
			return err
		}
	}
}

// loadRSVPs adds names and teammates to answers.
func loadRSVPs(ctx context.Context, tx pgx.Tx, rows []gatheringsdb.EventRsvp) ([]RSVP, error) {
	var people, users []uuid.UUID
	for _, r := range rows {
		if r.PersonID.Valid {
			people = append(people, r.PersonID.UUID)
		}
		for _, u := range []uuid.NullUUID{r.AddedBy, r.StatusChangedBy} {
			if u.Valid {
				users = append(users, u.UUID)
			}
		}
	}
	names, err := contacts.Names(ctx, tx, people)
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
	out := make([]RSVP, len(rows))
	for i, r := range rows {
		p := Person{ID: r.PersonID.UUID, Deleted: true}
		if n, ok := names[r.PersonID.UUID]; ok {
			p.FirstName, p.LastName, p.Deleted = n.FirstName, n.LastName, false
		}
		out[i] = RSVP{
			ID: r.ID, EventID: r.EventID, Person: p, Status: Status(r.Status), Source: Source(r.Source),
			AddedBy: mate(r.AddedBy), StatusChangedBy: mate(r.StatusChangedBy), StatusChangedAt: r.StatusChangedAt,
			PromotedAt: r.PromotedAt, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}
