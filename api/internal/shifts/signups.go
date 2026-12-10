package shifts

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
	"github.com/Writ-HQ/writ/api/internal/shifts/shiftsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// SignupStatus is where someone on a shift stands.
type SignupStatus string

// The statuses the team sees and sets. A request from a shift's page is
// held until its link is followed, and is not listed.
const (
	Confirmed SignupStatus = "confirmed"
	Cancelled SignupStatus = "cancelled"
	Attended  SignupStatus = "attended"
	NoShow    SignupStatus = "no_show"
	held      SignupStatus = "held"
)

// Source says who signed someone up.
type Source string

// The sources of a sign-up.
const (
	ByTeam   Source = "team"
	ByPublic Source = "public"
)

// Person is the volunteer. A deleted person has no names.
type Person struct {
	ID                  uuid.UUID
	FirstName, LastName string
	Deleted             bool
}

// Signup is someone on a shift.
type Signup struct {
	ID              uuid.UUID
	ShiftID         uuid.UUID
	Person          Person
	Status          SignupStatus
	Source          Source
	SignedUpBy      *Teammate
	StatusChangedBy *Teammate
	StatusChangedAt *time.Time
	// HoursID and Minutes are the hours recorded for it, once attended.
	HoursID   *uuid.UUID
	Minutes   *int
	CreatedAt time.Time
}

// ListSignups returns everyone on a shift, cancelled ones too, in the
// order they signed up.
func (s *Service) ListSignups(ctx context.Context, user auth.User, m tenants.Membership, shiftID uuid.UUID) ([]Signup, error) {
	if err := allowed(m, tenants.ShiftRead); err != nil {
		return nil, err
	}
	var out []Signup
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		if _, err := q.GetShift(ctx, shiftID); err != nil {
			return notFoundIfNoRows(err)
		}
		rows, err := q.ListSignups(ctx, shiftID)
		if err != nil {
			return err
		}
		out, err = loadSignups(ctx, tx, rows)
		return err
	})
	return out, wrap("listing a shift's sign-ups", err)
}

// CreateSignup puts one of the workspace's people on a shift, confirmed.
func (s *Service) CreateSignup(ctx context.Context, user auth.User, m tenants.Membership, shiftID, personID uuid.UUID) (Signup, error) {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return Signup{}, err
	}
	var out Signup
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		shift, err := lockShift(ctx, q, shiftID)
		if err != nil {
			return err
		}
		if !shift.EndsAt.After(s.now()) {
			return conflict("The shift is over.")
		}
		people, err := contacts.Names(ctx, tx, []uuid.UUID{personID})
		if err != nil {
			return err
		}
		if _, ok := people[personID]; !ok {
			return invalid("person_id", "person_id must be one of the workspace's people.")
		}
		if err := shift.roomFor(ctx, q, personID); err != nil {
			return err
		}
		row, err := q.CreateTeamSignup(ctx, shiftsdb.CreateTeamSignupParams{ShiftID: shiftID, PersonID: someone(personID), SignedUpBy: someone(user.ID)})
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict("The person is already on the shift.")
		}
		if err != nil {
			return err
		}
		got, err := loadSignups(ctx, tx, []shiftsdb.ShiftSignup{row})
		if err != nil {
			return err
		}
		out = got[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "shift_signup.created", EntityType: "shift_signup", EntityID: row.ID,
			Metadata: map[string]any{"shift_id": shiftID},
		})
	})
	return out, wrap("signing someone up", err)
}

// UpdateSignup cancels a place, marks it attended or a no-show, or
// confirms it again. Attended records the shift's hours for the person,
// on the day it started on the tenant's clock; anything else takes them
// away.
func (s *Service) UpdateSignup(ctx context.Context, user auth.User, m tenants.Membership, shiftID, id uuid.UUID, to SignupStatus) (Signup, error) {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return Signup{}, err
	}
	switch to {
	case Confirmed, Cancelled, Attended, NoShow:
	default:
		return Signup{}, invalid("status", "status must be confirmed, cancelled, attended or no_show.")
	}
	var out Signup
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		shift, err := lockShift(ctx, q, shiftID)
		if err != nil {
			return err
		}
		row, err := q.GetSignupForUpdate(ctx, shiftsdb.GetSignupForUpdateParams{ID: id, ShiftID: shiftID})
		if err != nil {
			return notFoundIfNoRows(err)
		}
		from := SignupStatus(row.Status)
		if from != to {
			if err := s.changeStatus(ctx, q, m, user, shift, row, to); err != nil {
				return err
			}
			row, err = q.SetSignupStatus(ctx, shiftsdb.SetSignupStatusParams{ID: id, Status: string(to), ChangedBy: someone(user.ID)})
			if err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "shift_signup.status_changed", EntityType: "shift_signup", EntityID: id,
				Metadata: map[string]any{"shift_id": shiftID, "from": from, "to": to},
			}); err != nil {
				return err
			}
		}
		got, err := loadSignups(ctx, tx, []shiftsdb.ShiftSignup{row})
		if err != nil {
			return err
		}
		out = got[0]
		return nil
	})
	return out, wrap("changing a sign-up", err)
}

// changeStatus checks a change of status and records or takes away the
// hours it brings.
func (s *Service) changeStatus(ctx context.Context, q *shiftsdb.Queries, m tenants.Membership, user auth.User, shift lockedShift,
	row shiftsdb.ShiftSignup, to SignupStatus) error {
	if (to == Attended || to == NoShow) && shift.StartsAt.After(s.now()) {
		return conflict("The shift has not started yet.")
	}
	// A cancelled place taken up again, whatever it becomes, needs the
	// person not to be on the shift since and a place to be free.
	if SignupStatus(row.Status) == Cancelled && to != Cancelled {
		if err := shift.roomFor(ctx, q, row.PersonID.UUID); err != nil {
			return err
		}
	}
	if to != Attended {
		return q.DeleteHoursOfSignup(ctx, someone(row.ID))
	}
	_, err := q.CreateHours(ctx, shiftsdb.CreateHoursParams{
		PersonID: row.PersonID.UUID, ShiftID: someone(shift.ID), SignupID: someone(row.ID), WorkedOn: m.Tenant.Today(shift.StartsAt),
		Minutes: int32(shiftMinutes(shift.StartsAt, shift.EndsAt)), RecordedBy: someone(user.ID), //nolint:gosec // at most MaxMinutes
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// lockedShift is a live shift, locked for the transaction, with the
// places taken.
type lockedShift struct {
	ID               uuid.UUID
	StartsAt, EndsAt time.Time
	Spots, Taken     int
	SkillIDs         []uuid.UUID
}

func lockShift(ctx context.Context, q *shiftsdb.Queries, id uuid.UUID) (lockedShift, error) {
	if _, err := q.GetShiftForUpdate(ctx, id); err != nil {
		return lockedShift{}, notFoundIfNoRows(err)
	}
	row, err := q.GetShift(ctx, id)
	if err != nil {
		return lockedShift{}, err
	}
	return lockedShift{
		ID: row.ID, StartsAt: row.StartsAt, EndsAt: row.EndsAt, Spots: int(row.Spots), Taken: int(row.Taken), SkillIDs: row.SkillIds,
	}, nil
}

// roomFor says whether the person can take a place on the shift: they
// are not on it already, and a place is free.
func (shift lockedShift) roomFor(ctx context.Context, q *shiftsdb.Queries, personID uuid.UUID) error {
	on, err := q.PersonOnShift(ctx, shiftsdb.PersonOnShiftParams{ShiftID: shift.ID, PersonID: someone(personID)})
	if err != nil {
		return err
	}
	if on {
		return conflict("The person is already on the shift.")
	}
	if shift.Taken >= shift.Spots {
		return ErrFull
	}
	return nil
}

// shiftMinutes is the hours a shift gives the people who attend it, in
// minutes: its length, at most a day.
func shiftMinutes(start, end time.Time) int {
	return min(int(end.Sub(start).Minutes()), MaxMinutes)
}

// loadSignups adds names, teammates and hours to sign-ups.
func loadSignups(ctx context.Context, tx pgx.Tx, rows []shiftsdb.ShiftSignup) ([]Signup, error) {
	var people, users, ids []uuid.UUID
	for _, r := range rows {
		ids = append(ids, r.ID)
		if r.PersonID.Valid {
			people = append(people, r.PersonID.UUID)
		}
		for _, u := range []uuid.NullUUID{r.SignedUpBy, r.StatusChangedBy} {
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
	hours, err := shiftsdb.New(tx).HoursOfSignups(ctx, ids)
	if err != nil {
		return nil, err
	}
	bySignup := make(map[uuid.UUID]shiftsdb.VolunteerHour, len(hours))
	for _, h := range hours {
		bySignup[h.SignupID.UUID] = h
	}
	mate := func(id uuid.NullUUID) *Teammate {
		if !id.Valid {
			return nil
		}
		return &Teammate{ID: id.UUID, DisplayName: team[id.UUID].DisplayName}
	}
	out := make([]Signup, len(rows))
	for i, r := range rows {
		p := Person{ID: r.PersonID.UUID, Deleted: true}
		if n, ok := names[r.PersonID.UUID]; ok {
			p.FirstName, p.LastName, p.Deleted = n.FirstName, n.LastName, false
		}
		out[i] = Signup{
			ID: r.ID, ShiftID: r.ShiftID, Person: p, Status: SignupStatus(r.Status), Source: Source(r.Source),
			SignedUpBy: mate(r.SignedUpBy), StatusChangedBy: mate(r.StatusChangedBy), StatusChangedAt: r.StatusChangedAt, CreatedAt: r.CreatedAt,
		}
		if h, ok := bySignup[r.ID]; ok {
			minutes := int(h.Minutes)
			out[i].HoursID, out[i].Minutes = &h.ID, &minutes
		}
	}
	return out, nil
}
