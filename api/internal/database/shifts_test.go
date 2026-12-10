package database_test

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/shifts/shiftsdb"
)

// shiftSeed is one of everything the shifts module keeps, in one tenant.
type shiftSeed struct {
	skillID, profileID, shiftID, signupID, holdID, hoursID uuid.UUID
	key                                                    string
	holdHash                                               []byte
}

// seedShifts adds, as the superuser, a skill, the person's profile, a
// public shift starting tomorrow with the person on it and a stranger's
// hold, and hours the person gave on it.
func seedShifts(t *testing.T, tenantID, personID uuid.UUID) shiftSeed {
	t.Helper()
	ctx := t.Context()
	var s shiftSeed
	s.key = shiftKey()
	sum := sha256.Sum256([]byte(uuid.NewString()))
	s.holdHash = sum[:]
	steps := []struct {
		sql  string
		args []any
		out  *uuid.UUID
	}{
		{"INSERT INTO volunteer_skills (tenant_id, name_en) VALUES ($1, 'First aid') RETURNING id", []any{tenantID}, &s.skillID},
		{`INSERT INTO volunteer_profiles (tenant_id, person_id, availability) VALUES ($1, $2, '{sat_morning}')
			ON CONFLICT (tenant_id, person_id) DO UPDATE SET availability = EXCLUDED.availability RETURNING id`, []any{tenantID, personID}, &s.profileID},
		{`INSERT INTO shifts (tenant_id, title_en, starts_at, ends_at, spots, public, public_key)
			VALUES ($1, 'Food bank', now() + interval '1 day', now() + interval '1 day 3 hours', 5, true, $2) RETURNING id`, []any{tenantID, s.key}, &s.shiftID},
	}
	for _, step := range steps {
		if err := db.Superuser.QueryRow(ctx, step.sql, step.args...).Scan(step.out); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Superuser.QueryRow(ctx,
		"INSERT INTO shift_signups (tenant_id, shift_id, person_id, status, source) VALUES ($1, $2, $3, 'confirmed', 'team') RETURNING id",
		tenantID, s.shiftID, personID).Scan(&s.signupID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx,
		`INSERT INTO shift_signups (tenant_id, shift_id, status, source, language, first_name, last_name, email, token_hash, held_until)
		VALUES ($1, $2, 'held', 'public', 'en', 'Robin', 'Example', 'robin@example.test', $3, now() + interval '1 day') RETURNING id`,
		tenantID, s.shiftID, s.holdHash).Scan(&s.holdID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx,
		"INSERT INTO volunteer_hours (tenant_id, person_id, shift_id, signup_id, worked_on, minutes) VALUES ($1, $2, $3, $4, current_date, 180) RETURNING id",
		tenantID, personID, s.shiftID, s.signupID).Scan(&s.hoursID); err != nil {
		t.Fatal(err)
	}
	return s
}

// shiftKey is a fresh key for a shift's page.
func shiftKey() string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

func TestTenantCannotReadOrWriteAnotherTenantsShifts(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, b := seedShifts(t, f.a.tenant.ID, f.a.person.ID), seedShifts(t, f.b.tenant.ID, f.b.person.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	bPerson := uuid.NullUUID{UUID: f.b.person.ID, Valid: true}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		now := time.Now()
		skills, err := q.ListSkills(ctx)
		if err != nil || len(skills) != 1 || skills[0].ID != a.skillID {
			t.Errorf("tenant A's skills = %v (%v), want only its own", skills, err)
		}
		if _, err := q.GetSkillForUpdate(ctx, b.skillID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's skill: err = %v", err)
		}
		if got, err := q.LiveSkillsAmong(ctx, []uuid.UUID{a.skillID, b.skillID}); err != nil || !slices.Equal(got, []uuid.UUID{a.skillID}) {
			t.Errorf("tenant A's live skills among both = %v (%v)", got, err)
		}
		if _, err := q.GetProfile(ctx, f.b.person.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's profile: err = %v", err)
		}
		if _, err := q.GetShift(ctx, b.shiftID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's shift: err = %v", err)
		}
		if _, err := q.GetAnyShift(ctx, b.shiftID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's shift, deleted or not: err = %v", err)
		}
		if _, err := q.ShiftStartsAt(ctx, b.shiftID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading where tenant B's shift starts: err = %v", err)
		}
		shifts, err := q.ListUpcomingShifts(ctx, shiftsdb.ListUpcomingShiftsParams{Now: now, PageSize: 10})
		if err != nil || len(shifts) != 1 || shifts[0].ID != a.shiftID || shifts[0].Taken != 2 {
			t.Errorf("tenant A's shifts = %v (%v), want only its own with two places taken", shifts, err)
		}
		if got, err := q.ListSignups(ctx, b.shiftID); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's sign-ups: %v (%v)", got, err)
		}
		if _, err := q.GetAnySignupForUpdate(ctx, b.holdID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's hold: err = %v", err)
		}
		if on, err := q.PersonOnShift(ctx, shiftsdb.PersonOnShiftParams{ShiftID: b.shiftID, PersonID: bPerson}); err != nil || on {
			t.Errorf("tenant A sees tenant B's person on its shift: %v (%v)", on, err)
		}
		if got, err := q.UpcomingSignupsOf(ctx, shiftsdb.UpcomingSignupsOfParams{PersonID: bPerson, Now: now}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's shifts: %v (%v)", got, err)
		}
		if got, err := q.SignupsOfPersonForUpdate(ctx, bPerson); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's places: %v (%v)", got, err)
		}
		if got, err := q.HoursOfSignups(ctx, []uuid.UUID{b.signupID}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's hours by sign-up: %v (%v)", got, err)
		}
		if got, err := q.ListPersonHours(ctx, shiftsdb.ListPersonHoursParams{PersonID: f.b.person.ID, PageSize: 10}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's hours: %v (%v)", got, err)
		}
		if n, err := q.PersonMinutes(ctx, f.b.person.ID); err != nil || n != 0 {
			t.Errorf("tenant A counts %d of tenant B's minutes (%v)", n, err)
		}
		if _, err := q.GetHoursForUpdate(ctx, b.hoursID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's hours: err = %v", err)
		}
		if _, err := q.GetHoursWithShift(ctx, b.hoursID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's hours with their shift: err = %v", err)
		}
		// Writes that name tenant B's rows change nothing.
		if err := q.DeleteShift(ctx, b.shiftID); err != nil {
			return err
		}
		if err := q.DeleteHours(ctx, b.hoursID); err != nil {
			return err
		}
		if err := q.MoveHours(ctx, shiftsdb.MoveHoursParams{ToPerson: f.a.person.ID, FromPerson: f.b.person.ID}); err != nil {
			return err
		}
		if err := q.MoveSignup(ctx, shiftsdb.MoveSignupParams{ID: b.signupID, PersonID: uuid.NullUUID{UUID: f.a.person.ID, Valid: true}}); err != nil {
			return err
		}
		if n, err := q.SetHoldToken(ctx, shiftsdb.SetHoldTokenParams{ID: b.holdID, TokenHash: a.holdHash}); err != nil || n != 0 {
			t.Errorf("tenant A set the token on %d of tenant B's holds (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var shiftDeleted, hoursDeleted bool
	var hoursPerson, signupPerson uuid.UUID
	if err := db.Superuser.QueryRow(ctx, `SELECT
		(SELECT deleted_at IS NOT NULL FROM shifts WHERE id = $1), (SELECT deleted_at IS NOT NULL FROM volunteer_hours WHERE id = $2),
		(SELECT person_id FROM volunteer_hours WHERE id = $2), (SELECT person_id FROM shift_signups WHERE id = $3)`,
		b.shiftID, b.hoursID, b.signupID).Scan(&shiftDeleted, &hoursDeleted, &hoursPerson, &signupPerson); err != nil {
		t.Fatal(err)
	}
	if shiftDeleted || hoursDeleted || hoursPerson != f.b.person.ID || signupPerson != f.b.person.ID {
		t.Errorf("tenant A changed tenant B's shifts: shift deleted %v, hours deleted %v, hours of %v, place of %v",
			shiftDeleted, hoursDeleted, hoursPerson, signupPerson)
	}

	requireSQLState(t, inA(t, "INSERT INTO volunteer_skills (tenant_id, name_en) VALUES ($1, 'x')", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO shifts (tenant_id, title_en, starts_at, ends_at, spots, public_key) VALUES ($1, 'x', now(), now() + interval '1 hour', 1, $2)",
		f.b.tenant.ID, shiftKey()), insufficientPrivilege)
	// A tenant's rows name only its own people, shifts and sign-ups.
	requireSQLState(t, inA(t, "INSERT INTO volunteer_profiles (tenant_id, person_id) VALUES ($1, $2)", f.a.tenant.ID, f.b.person.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO shift_signups (tenant_id, shift_id, person_id, status, source) VALUES ($1, $2, $3, 'confirmed', 'team')",
		f.a.tenant.ID, b.shiftID, f.a.person.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO shift_signups (tenant_id, shift_id, person_id, status, source) VALUES ($1, $2, $3, 'confirmed', 'team')",
		f.a.tenant.ID, a.shiftID, f.b.person.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO volunteer_hours (tenant_id, person_id, worked_on, minutes) VALUES ($1, $2, current_date, 60)",
		f.a.tenant.ID, f.b.person.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO volunteer_hours (tenant_id, person_id, shift_id, signup_id, worked_on, minutes) VALUES ($1, $2, $3, $4, current_date, 60)",
		f.a.tenant.ID, f.a.person.ID, a.shiftID, b.signupID), "23503")
	for _, table := range []string{"volunteer_skills", "volunteer_profiles", "shifts", "shift_signups", "volunteer_hours"} {
		requireSQLState(t, inA(t, "UPDATE "+table+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
		requireSQLState(t, inA(t, "DELETE FROM "+table), insufficientPrivilege)
	}

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE volunteer_skills SET name_en = NULL",
		"UPDATE volunteer_profiles SET availability = '{someday}'",
		"UPDATE shifts SET title_en = NULL",
		"UPDATE shifts SET ends_at = starts_at",
		"UPDATE shifts SET ends_at = starts_at + interval '25 hours'",
		"UPDATE shifts SET spots = 0",
		"UPDATE shifts SET public_key = 'UPPER-case'",
		"UPDATE shift_signups SET email = NULL WHERE status = 'held'",
		"UPDATE shift_signups SET person_id = NULL WHERE status = 'confirmed'",
		"UPDATE shift_signups SET email = 'a@example.test' WHERE status = 'confirmed'",
		"UPDATE volunteer_hours SET minutes = 0",
		"UPDATE volunteer_hours SET minutes = 1441",
		"UPDATE volunteer_hours SET shift_id = NULL",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	// One place per person on a shift, and hours once per place.
	requireSQLState(t, inA(t, "INSERT INTO shift_signups (tenant_id, shift_id, person_id, status, source) VALUES ($1, $2, $3, 'confirmed', 'team')",
		f.a.tenant.ID, a.shiftID, f.a.person.ID), "23505")
	requireSQLState(t, inA(t, "INSERT INTO volunteer_hours (tenant_id, person_id, shift_id, signup_id, worked_on, minutes) VALUES ($1, $2, $3, $4, current_date, 60)",
		f.a.tenant.ID, f.a.person.ID, a.shiftID, a.signupID), "23505")
	requireSQLState(t, inA(t, "UPDATE shifts SET public_key = $1", b.key), "23505")
}

func TestShiftLookupsAreLockedDown(t *testing.T) {
	ctx := t.Context()
	for _, fn := range []string{"public.find_volunteer_shift(text)", "public.find_shift_signup(bytea)"} {
		var owner string
		var securityDefiner, appCanExecute, publicCanExecute bool
		var config []string
		err := db.Superuser.QueryRow(ctx, `
			SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
			       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
			       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
			FROM pg_proc p
			WHERE p.oid = $1::regprocedure`, fn,
		).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
		if err != nil {
			t.Fatal(err)
		}
		if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
			t.Errorf("%s: owner=%s security definer=%v writ_app execute=%v public execute=%v",
				fn, owner, securityDefiner, appCanExecute, publicCanExecute)
		}
		if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
			t.Errorf("%s: function settings = %v, want a fixed search_path", fn, config)
		}
	}

	f := newFixture(t)
	b := seedShifts(t, f.b.tenant.ID, f.b.person.ID)
	// A shift that is not public and a deleted one are not found.
	hidden, deleted := shiftKey(), shiftKey()
	for _, s := range []struct {
		key     string
		public  bool
		deleted bool
	}{{hidden, false, false}, {deleted, true, true}} {
		if _, err := db.Superuser.Exec(ctx, `INSERT INTO shifts (tenant_id, title_en, starts_at, ends_at, spots, public, public_key, deleted_at)
			VALUES ($1, 'Other', now(), now() + interval '1 hour', 1, $2, $3, CASE WHEN $4 THEN now() END)`,
			f.b.tenant.ID, s.public, s.key, s.deleted); err != nil {
			t.Fatal(err)
		}
	}

	// With no tenant, each function finds exactly the one shift or hold
	// it is given, and nothing for anything else.
	err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := shiftsdb.New(tx)
		found, err := q.FindPublicShift(ctx, b.key)
		if err != nil {
			return err
		}
		if found.TenantID != f.b.tenant.ID || found.ShiftID != b.shiftID {
			t.Errorf("found %+v, want tenant B's shift", found)
		}
		for _, key := range []string{hidden, deleted, shiftKey(), "", "%", "ABCDEFGHJKMN", b.key + "x"} {
			if _, err := q.FindPublicShift(ctx, key); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindPublicShift(%q) err = %v, want no rows", key, err)
			}
		}
		hold, err := q.FindSignupByToken(ctx, b.holdHash)
		if err != nil {
			return err
		}
		if hold.TenantID != f.b.tenant.ID || hold.SignupID != b.holdID {
			t.Errorf("found %+v, want tenant B's hold", hold)
		}
		other := make([]byte, 32)
		_, _ = rand.Read(other)
		for _, hash := range [][]byte{other, b.holdHash[:31], nil} {
			if _, err := q.FindSignupByToken(ctx, hash); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindSignupByToken(%x) err = %v, want no rows", hash, err)
			}
		}
		// The settings they use are cleared again, and writ_app sees
		// nothing by setting them itself.
		for _, name := range []string{"app.shift_key", "app.shift_signup_token_hash"} {
			var setting string
			if err := tx.QueryRow(ctx, "SELECT current_setting($1, true)", name).Scan(&setting); err != nil {
				return err
			}
			if setting != "" {
				t.Errorf("%s is left as %q", name, setting)
			}
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.shift_key', $1, true), set_config('app.shift_signup_token_hash', encode($2::bytea, 'hex'), true)",
			b.key, b.holdHash); err != nil {
			return err
		}
		rows := visibleRows(t, tx)
		if rows["shifts"] != 0 || rows["shift_signups"] != 0 {
			t.Errorf("writ_app sees %d shifts and %d sign-ups by setting the lookup settings itself", rows["shifts"], rows["shift_signups"])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
