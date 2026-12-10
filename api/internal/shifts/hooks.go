package shifts

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/shifts/shiftsdb"
)

// MovePersonShifts moves one person's places on shifts, hours and skills
// to another, inside tx, when the contacts module merges the two (a
// contacts.MergeHook). Where both are on the same shift, the place
// further along is kept (attended, then no-show, then confirmed; the kept
// person's on a tie) and the other is cancelled, with its hours, so no
// shift counts twice. Skills and availability are joined.
func MovePersonShifts(ctx context.Context, tx pgx.Tx, _, from, to uuid.UUID) error {
	q := shiftsdb.New(tx)
	keeping, err := q.SignupsOfPersonForUpdate(ctx, someone(to))
	if err != nil {
		return err
	}
	kept := map[uuid.UUID]shiftsdb.ShiftSignup{}
	for _, g := range keeping {
		if SignupStatus(g.Status) != Cancelled {
			kept[g.ShiftID] = g
		}
	}
	moving, err := q.SignupsOfPersonForUpdate(ctx, someone(from))
	if err != nil {
		return err
	}
	for _, g := range moving {
		other, clash := kept[g.ShiftID]
		cancel := clash && SignupStatus(g.Status) != Cancelled
		if cancel && progress(SignupStatus(g.Status)) > progress(SignupStatus(other.Status)) {
			// The duplicate's place is the one to keep: the kept
			// person's gives way.
			if err := cancelPlace(ctx, q, other, to); err != nil {
				return err
			}
			cancel = false
		}
		if cancel {
			if err := cancelPlace(ctx, q, g, to); err != nil {
				return err
			}
			continue
		}
		if err := q.MoveSignup(ctx, shiftsdb.MoveSignupParams{ID: g.ID, PersonID: someone(to)}); err != nil {
			return err
		}
	}
	if err := q.MoveHours(ctx, shiftsdb.MoveHoursParams{ToPerson: to, FromPerson: from}); err != nil {
		return err
	}
	dupProfile, err := q.GetProfile(ctx, from)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	keptProfile, err := q.GetProfile(ctx, to)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		keptProfile = shiftsdb.VolunteerProfile{SkillIds: []uuid.UUID{}, Availability: []string{}}
	case err != nil:
		return err
	}
	skills := keptProfile.SkillIds
	for _, id := range dupProfile.SkillIds {
		if !slices.Contains(skills, id) && len(skills) < MaxSkills {
			skills = append(skills, id)
		}
	}
	slots, err := validSlots(toSlots(append(slices.Clone(keptProfile.Availability), dupProfile.Availability...)))
	if err != nil {
		return err
	}
	_, err = q.SetProfile(ctx, shiftsdb.SetProfileParams{PersonID: to, SkillIds: skills, Availability: slotStrings(slots), UpdatedBy: keptProfile.UpdatedBy})
	return err
}

// progress orders a place's statuses for merging: how far along it is.
func progress(status SignupStatus) int {
	return map[SignupStatus]int{Confirmed: 1, NoShow: 2, Attended: 3}[status]
}

// cancelPlace cancels a place, as the kept person's, and deletes its hours.
func cancelPlace(ctx context.Context, q *shiftsdb.Queries, g shiftsdb.ShiftSignup, to uuid.UUID) error {
	if err := q.DeleteHoursOfSignup(ctx, someone(g.ID)); err != nil {
		return err
	}
	return q.MoveSignup(ctx, shiftsdb.MoveSignupParams{ID: g.ID, PersonID: someone(to), Cancel: true})
}

// The functions below are for package purge (decision 0021), inside
// database.WithPurge.

// PurgeShiftsOf deletes for good the people's places on shifts, their
// hours and their skills, before the people go. It returns how many
// places and hours went.
func PurgeShiftsOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, error) {
	if len(personIDs) == 0 {
		return 0, nil
	}
	q := shiftsdb.New(tx)
	hours, err := q.PurgeHoursOfPeople(ctx, personIDs)
	if err != nil {
		return 0, err
	}
	places, err := q.PurgeSignupsOfPeople(ctx, personIDs)
	if err != nil {
		return 0, err
	}
	if _, err := q.PurgeProfilesOfPeople(ctx, personIDs); err != nil {
		return 0, err
	}
	return hours + places, nil
}

// PurgeShiftsRetention deletes for good the holds that ran out before now
// (what strangers typed and was never confirmed), and shifts and hours
// deleted before deleted, with the deleted shifts' places. Hours given on
// those shifts stay the volunteers'. It returns how many shifts, places
// and hours went.
func PurgeShiftsRetention(ctx context.Context, tx pgx.Tx, deleted, now time.Time) (int64, error) {
	q := shiftsdb.New(tx)
	holds, err := q.PurgeExpiredHolds(ctx, &now)
	if err != nil {
		return 0, err
	}
	if err := q.DetachHoursOfDeletedShifts(ctx, &deleted); err != nil {
		return 0, err
	}
	places, err := q.PurgeSignupsOfDeletedShifts(ctx, &deleted)
	if err != nil {
		return 0, err
	}
	shifts, err := q.PurgeDeletedShifts(ctx, &deleted)
	if err != nil {
		return 0, err
	}
	hours, err := q.PurgeDeletedHours(ctx, &deleted)
	if err != nil {
		return 0, err
	}
	return holds + places + shifts + hours, nil
}
