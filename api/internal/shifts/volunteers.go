package shifts

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/shifts/shiftsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Slot is a part of a day of the week a volunteer may be free, such as
// mon_morning or sat_evening.
type Slot string

// Slots are every slot, in the week's order.
var Slots = func() []Slot {
	var out []Slot
	for _, d := range []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"} {
		for _, p := range []string{"morning", "afternoon", "evening"} {
			out = append(out, Slot(d+"_"+p))
		}
	}
	return out
}()

// toSlots and slotStrings convert slots from and to how they are stored.
func toSlots(in []string) []Slot {
	out := make([]Slot, len(in))
	for i, s := range in {
		out[i] = Slot(s)
	}
	return out
}

func slotStrings(in []Slot) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = string(s)
	}
	return out
}

// Volunteering is a person as a volunteer.
type Volunteering struct {
	PersonID     uuid.UUID
	SkillIDs     []uuid.UUID
	Availability []Slot
	// Minutes is their hours in all.
	Minutes int64
	// Upcoming are the shifts they are on that are not over, soonest
	// first.
	Upcoming []UpcomingShift
}

// UpcomingShift is a shift a person is on.
type UpcomingShift struct {
	SignupID, ShiftID uuid.UUID
	TitleEN, TitleFR  *string
	StartsAt, EndsAt  time.Time
}

// Hours are hours a person gave.
type Hours struct {
	ID       uuid.UUID
	PersonID uuid.UUID
	// ShiftID, the shift's titles and SignupID are nil for hours logged
	// by hand.
	ShiftID                    *uuid.UUID
	ShiftTitleEN, ShiftTitleFR *string
	SignupID                   *uuid.UUID
	WorkedOn                   time.Time
	Minutes                    int
	Note                       string
	RecordedBy                 *Teammate
	CreatedAt, UpdatedAt       time.Time
}

// HoursInput is hours as sent.
type HoursInput struct {
	WorkedOn time.Time
	Minutes  int
	Note     string
}

// GetVolunteering returns a person's skills, availability, hours in all
// and the shifts they are on next.
func (s *Service) GetVolunteering(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID) (Volunteering, error) {
	if err := allowed(m, tenants.ShiftRead); err != nil {
		return Volunteering{}, err
	}
	var out Volunteering
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := livePerson(ctx, tx, personID); err != nil {
			return err
		}
		var err error
		out, err = s.volunteering(ctx, tx, personID)
		return err
	})
	return out, wrap("reading a volunteer", err)
}

// SetVolunteering replaces a person's skills and availability.
func (s *Service) SetVolunteering(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, skillIDs []uuid.UUID, availability []Slot) (Volunteering, error) {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return Volunteering{}, err
	}
	slots, err := validSlots(availability)
	if err != nil {
		return Volunteering{}, err
	}
	var out Volunteering
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := livePerson(ctx, tx, personID); err != nil {
			return err
		}
		q := shiftsdb.New(tx)
		var had []uuid.UUID
		was, err := q.GetProfile(ctx, personID)
		switch {
		case err == nil:
			had = was.SkillIds
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		skills, err := checkSkills(ctx, q, skillIDs, had, MaxSkills)
		if err != nil {
			return err
		}
		if _, err := q.SetProfile(ctx, shiftsdb.SetProfileParams{PersonID: personID, SkillIds: skills, Availability: slotStrings(slots), UpdatedBy: someone(user.ID)}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "volunteer_profile.updated", EntityType: "person", EntityID: personID,
		}); err != nil {
			return err
		}
		out, err = s.volunteering(ctx, tx, personID)
		return err
	})
	return out, wrap("changing a volunteer", err)
}

func (s *Service) volunteering(ctx context.Context, tx pgx.Tx, personID uuid.UUID) (Volunteering, error) {
	q := shiftsdb.New(tx)
	out := Volunteering{PersonID: personID, SkillIDs: []uuid.UUID{}, Availability: []Slot{}}
	p, err := q.GetProfile(ctx, personID)
	switch {
	case err == nil:
		out.SkillIDs, out.Availability = p.SkillIds, toSlots(p.Availability)
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	if out.Minutes, err = q.PersonMinutes(ctx, personID); err != nil {
		return out, err
	}
	rows, err := q.UpcomingSignupsOf(ctx, shiftsdb.UpcomingSignupsOfParams{PersonID: someone(personID), Now: s.now()})
	if err != nil {
		return out, err
	}
	out.Upcoming = make([]UpcomingShift, len(rows))
	for i, r := range rows {
		out.Upcoming[i] = UpcomingShift{SignupID: r.ID, ShiftID: r.ShiftID, TitleEN: r.TitleEn, TitleFR: r.TitleFr, StartsAt: r.StartsAt, EndsAt: r.EndsAt}
	}
	return out, nil
}

// validSlots returns the slots without repeats, in the week's order.
func validSlots(in []Slot) ([]Slot, error) {
	out := []Slot{}
	for _, slot := range Slots {
		if slices.Contains(in, slot) {
			out = append(out, slot)
		}
	}
	for _, slot := range in {
		if !slices.Contains(Slots, slot) {
			return nil, invalid("availability", "availability must name parts of days, such as mon_morning or sat_evening.")
		}
	}
	return out, nil
}

// ListHours returns one page of a person's hours, latest day first, and
// the cursor for the next page ("" for the last).
func (s *Service) ListHours(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, cursor string, limit int) ([]Hours, string, error) {
	if err := allowed(m, tenants.ShiftRead); err != nil {
		return nil, "", err
	}
	before, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	var out []Hours
	var next string
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		if err := livePerson(ctx, tx, personID); err != nil {
			return err
		}
		q := shiftsdb.New(tx)
		var beforeOn *time.Time
		if before != uuid.Nil {
			on, err := q.HoursWorkedOn(ctx, shiftsdb.HoursWorkedOnParams{ID: before, PersonID: personID})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidCursor
			}
			if err != nil {
				return err
			}
			beforeOn = &on
		}
		rows, err := q.ListPersonHours(ctx, shiftsdb.ListPersonHoursParams{PersonID: personID, BeforeOn: beforeOn, BeforeID: before, PageSize: int32(limit + 1)}) //nolint:gosec // a page size
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		withShift := make([]shiftsdb.GetHoursWithShiftRow, len(rows))
		for i, r := range rows {
			withShift[i] = shiftsdb.GetHoursWithShiftRow(r)
		}
		out, err = loadHours(ctx, tx, withShift)
		return err
	})
	return out, next, wrap("listing hours", err)
}

// CreateHours logs hours a person gave outside the shifts.
func (s *Service) CreateHours(ctx context.Context, user auth.User, m tenants.Membership, personID uuid.UUID, in HoursInput) (Hours, error) {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return Hours{}, err
	}
	if err := validHours(&in, m.Tenant.Today(s.now())); err != nil {
		return Hours{}, err
	}
	var out Hours
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		people, err := contacts.Names(ctx, tx, []uuid.UUID{personID})
		if err != nil {
			return err
		}
		if _, ok := people[personID]; !ok {
			return invalid("person_id", "person_id must be one of the workspace's people.")
		}
		q := shiftsdb.New(tx)
		row, err := q.CreateHours(ctx, shiftsdb.CreateHoursParams{
			PersonID: personID, WorkedOn: in.WorkedOn, Minutes: int32(in.Minutes), Note: in.Note, RecordedBy: someone(user.ID), //nolint:gosec // checked against MaxMinutes
		})
		if err != nil {
			return err
		}
		if out, err = oneHours(ctx, tx, row.ID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "volunteer_hours.recorded", EntityType: "volunteer_hours", EntityID: row.ID,
			Metadata: map[string]any{"person_id": personID},
		})
	})
	return out, wrap("logging hours", err)
}

// UpdateHours changes the day, length and note of hours, from a shift too.
func (s *Service) UpdateHours(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, in HoursInput) (Hours, error) {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return Hours{}, err
	}
	if err := validHours(&in, m.Tenant.Today(s.now())); err != nil {
		return Hours{}, err
	}
	var out Hours
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		if _, err := q.GetHoursForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if _, err := q.UpdateHours(ctx, shiftsdb.UpdateHoursParams{ID: id, WorkedOn: in.WorkedOn, Minutes: int32(in.Minutes), Note: in.Note}); err != nil { //nolint:gosec // checked against MaxMinutes
			return err
		}
		var err error
		if out, err = oneHours(ctx, tx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "volunteer_hours.updated", EntityType: "volunteer_hours", EntityID: id,
		})
	})
	return out, wrap("changing hours", err)
}

// DeleteHours deletes hours.
func (s *Service) DeleteHours(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.ShiftWrite); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		if _, err := q.GetHoursForUpdate(ctx, id); err != nil {
			return notFoundIfNoRows(err)
		}
		if err := q.DeleteHours(ctx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "volunteer_hours.deleted", EntityType: "volunteer_hours", EntityID: id,
		})
	})
	return wrap("deleting hours", err)
}

func validHours(in *HoursInput, today time.Time) error {
	if in.WorkedOn.IsZero() {
		return &InvalidError{Field: "worked_on", Required: true, Message: "worked_on is required."}
	}
	if in.WorkedOn.After(today) || in.WorkedOn.Year() < 2000 {
		return invalid("worked_on", "worked_on must be a day from 2000 to today.")
	}
	if in.Minutes < 1 || in.Minutes > MaxMinutes {
		return invalid("minutes", "minutes must be from 1 to %d.", MaxMinutes)
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > MaxNoteRunes || !utf8.ValidString(in.Note) {
		return invalid("note", "note must be at most %d characters.", MaxNoteRunes)
	}
	return nil
}

func oneHours(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Hours, error) {
	row, err := shiftsdb.New(tx).GetHoursWithShift(ctx, id)
	if err != nil {
		return Hours{}, err
	}
	got, err := loadHours(ctx, tx, []shiftsdb.GetHoursWithShiftRow{row})
	if err != nil {
		return Hours{}, err
	}
	return got[0], nil
}

func loadHours(ctx context.Context, tx pgx.Tx, rows []shiftsdb.GetHoursWithShiftRow) ([]Hours, error) {
	var users []uuid.UUID
	for _, r := range rows {
		if r.RecordedBy.Valid {
			users = append(users, r.RecordedBy.UUID)
		}
	}
	team, err := auth.People(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	out := make([]Hours, len(rows))
	for i, r := range rows {
		h := Hours{
			ID: r.ID, PersonID: r.PersonID, ShiftTitleEN: r.ShiftTitleEn, ShiftTitleFR: r.ShiftTitleFr, WorkedOn: r.WorkedOn,
			Minutes: int(r.Minutes), Note: r.Note, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		if r.ShiftID.Valid {
			h.ShiftID = &r.ShiftID.UUID
		}
		if r.SignupID.Valid {
			h.SignupID = &r.SignupID.UUID
		}
		if r.RecordedBy.Valid {
			h.RecordedBy = &Teammate{ID: r.RecordedBy.UUID, DisplayName: team[r.RecordedBy.UUID].DisplayName}
		}
		out[i] = h
	}
	return out, nil
}

// livePerson is ErrNotFound unless the person is one of the tenant's live
// people.
func livePerson(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	people, err := contacts.Names(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return err
	}
	if _, ok := people[id]; !ok {
		return ErrNotFound
	}
	return nil
}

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
