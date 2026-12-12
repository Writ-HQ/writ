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
	"github.com/Writ-HQ/writ/api/internal/gatherings/gatheringsdb"
)

// eventSeed is one of everything the events module keeps, in one tenant.
type eventSeed struct {
	eventID, rsvpID, pendingID uuid.UUID
	key                        string
	pendingHash                []byte
}

// seedEvents adds, as the superuser, a public event tomorrow with the
// person going and a stranger's answer waiting to be confirmed.
func seedEvents(t *testing.T, tenantID, personID uuid.UUID) eventSeed {
	t.Helper()
	ctx := t.Context()
	var s eventSeed
	s.key = shiftKey()
	sum := sha256.Sum256([]byte(uuid.NewString()))
	s.pendingHash = sum[:]
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO events (tenant_id, title_en, place, starts_at, ends_at, capacity, public, public_key)
		VALUES ($1, 'Town hall', '1 Example Street', now() + interval '1 day', now() + interval '1 day 2 hours', 50, true, $2) RETURNING id`,
		tenantID, s.key).Scan(&s.eventID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO event_rsvps (tenant_id, event_id, person_id, status, source, confirmed_at)
		VALUES ($1, $2, $3, 'going', 'team', now()) RETURNING id`, tenantID, s.eventID, personID).Scan(&s.rsvpID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx,
		`INSERT INTO event_rsvps (tenant_id, event_id, status, source, language, first_name, last_name, email, token_hash, pending_until)
		VALUES ($1, $2, 'pending', 'public', 'fr', 'Robin', 'Example', 'robin@example.test', $3, now() + interval '7 days') RETURNING id`,
		tenantID, s.eventID, s.pendingHash).Scan(&s.pendingID); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTenantCannotReadOrWriteAnotherTenantsEvents(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, b := seedEvents(t, f.a.tenant.ID, f.a.person.ID), seedEvents(t, f.b.tenant.ID, f.b.person.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	bPerson := uuid.NullUUID{UUID: f.b.person.ID, Valid: true}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		list, err := q.ListUpcomingEvents(ctx, gatheringsdb.ListUpcomingEventsParams{Now: time.Now(), PageSize: 10})
		if err != nil || len(list) != 1 || list[0].ID != a.eventID || list[0].Going != 1 {
			t.Errorf("tenant A's events = %v (%v), want only its own with one going", list, err)
		}
		if _, err := q.GetEvent(ctx, b.eventID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's event: err = %v", err)
		}
		if _, err := q.GetAnyEvent(ctx, b.eventID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's event, deleted or not: err = %v", err)
		}
		if got, err := q.ListRsvps(ctx, b.eventID); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's answers: %v (%v)", got, err)
		}
		if _, err := q.GetAnyRsvp(ctx, b.pendingID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's pending answer: err = %v", err)
		}
		if _, err := q.PersonAnswer(ctx, gatheringsdb.PersonAnswerParams{EventID: b.eventID, PersonID: bPerson}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's person's answer: err = %v", err)
		}
		if got, err := q.RsvpsOfPersonForUpdate(ctx, bPerson); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's answers: %v (%v)", got, err)
		}
		if got, err := q.PersonEvents(ctx, gatheringsdb.PersonEventsParams{PersonID: bPerson, PageSize: 10}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's events: %v (%v)", got, err)
		}
		if got, err := q.Timeline(ctx, gatheringsdb.TimelineParams{PersonID: bPerson, PageSize: 10}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's person's timeline: %v (%v)", got, err)
		}
		// Writes that name tenant B's rows change nothing.
		if err := q.DeleteEvent(ctx, b.eventID); err != nil {
			return err
		}
		if err := q.CancelEvent(ctx, gatheringsdb.CancelEventParams{ID: b.eventID}); err != nil {
			return err
		}
		if _, err := q.SetRsvpStatus(ctx, gatheringsdb.SetRsvpStatusParams{ID: b.rsvpID, Status: "cancelled"}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A changing tenant B's answer: err = %v", err)
		}
		if err := q.MoveRsvp(ctx, gatheringsdb.MoveRsvpParams{ID: b.rsvpID, PersonID: uuid.NullUUID{UUID: f.a.person.ID, Valid: true}}); err != nil {
			return err
		}
		if n, err := q.SetPendingToken(ctx, gatheringsdb.SetPendingTokenParams{ID: b.pendingID, TokenHash: a.pendingHash}); err != nil || n != 0 {
			t.Errorf("tenant A set the token on %d of tenant B's answers (%v)", n, err)
		}
		if n, err := q.MarkReminded(ctx, b.rsvpID); err != nil || n != 0 {
			t.Errorf("tenant A marked %d of tenant B's answers reminded (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var cancelled, deleted bool
	var status string
	var who uuid.UUID
	if err := db.Superuser.QueryRow(ctx, `SELECT
		(SELECT cancelled_at IS NOT NULL FROM events WHERE id = $1), (SELECT deleted_at IS NOT NULL FROM events WHERE id = $1),
		(SELECT status FROM event_rsvps WHERE id = $2), (SELECT person_id FROM event_rsvps WHERE id = $2)`,
		b.eventID, b.rsvpID).Scan(&cancelled, &deleted, &status, &who); err != nil {
		t.Fatal(err)
	}
	if cancelled || deleted || status != "going" || who != f.b.person.ID {
		t.Errorf("tenant A changed tenant B's event: cancelled %v, deleted %v, answer %s of %v", cancelled, deleted, status, who)
	}

	requireSQLState(t, inA(t, `INSERT INTO events (tenant_id, title_en, starts_at, ends_at, public_key)
		VALUES ($1, 'x', now(), now() + interval '1 hour', $2)`, f.b.tenant.ID, shiftKey()), insufficientPrivilege)
	// A tenant's answers name only its own events and people.
	requireSQLState(t, inA(t, `INSERT INTO event_rsvps (tenant_id, event_id, person_id, status, source)
		VALUES ($1, $2, $3, 'going', 'team')`, f.a.tenant.ID, b.eventID, f.a.person.ID), "23503")
	requireSQLState(t, inA(t, `INSERT INTO event_rsvps (tenant_id, event_id, person_id, status, source)
		VALUES ($1, $2, $3, 'going', 'team')`, f.a.tenant.ID, a.eventID, f.b.person.ID), "23503")
	for _, table := range []string{"events", "event_rsvps"} {
		requireSQLState(t, inA(t, "UPDATE "+table+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
		requireSQLState(t, inA(t, "DELETE FROM "+table), insufficientPrivilege)
	}

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE events SET title_en = NULL",
		"UPDATE events SET capacity = 0",
		"UPDATE events SET ends_at = starts_at",
		"UPDATE events SET ends_at = starts_at + interval '8 days'",
		"UPDATE events SET public_key = 'UPPER-case'",
		"UPDATE events SET online_url = 'http://example.test/meet'",
		"UPDATE events SET place = E'Town\nhall'",
		"UPDATE event_rsvps SET status = 'maybe'",
		"UPDATE event_rsvps SET email = NULL WHERE status = 'pending'",
		"UPDATE event_rsvps SET person_id = NULL WHERE status = 'going'",
		"UPDATE event_rsvps SET email = 'a@example.test' WHERE status = 'going'",
		"UPDATE event_rsvps SET status = 'waitlisted', queued_at = NULL WHERE status = 'going'",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	// One live answer per person and event.
	requireSQLState(t, inA(t, `INSERT INTO event_rsvps (tenant_id, event_id, person_id, status, source)
		VALUES ($1, $2, $3, 'going', 'team')`, f.a.tenant.ID, a.eventID, f.a.person.ID), "23505")
	requireSQLState(t, inA(t, "UPDATE events SET public_key = $1", b.key), "23505")
}

func TestEventLookupsAreLockedDown(t *testing.T) {
	ctx := t.Context()
	for _, fn := range []string{"public.find_event(text)", "public.find_event_rsvp(bytea)",
		"public.events_starting_between(timestamptz, timestamptz)"} {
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
	b := seedEvents(t, f.b.tenant.ID, f.b.person.ID)
	// An event that is not public, a deleted one and a cancelled one; only
	// the cancelled one has a page, and none is reminded.
	private, deleted, cancelled := shiftKey(), shiftKey(), shiftKey()
	for _, e := range []struct {
		key                        string
		public, deleted, cancelled bool
	}{{private, false, false, false}, {deleted, true, true, false}, {cancelled, true, false, true}} {
		if _, err := db.Superuser.Exec(ctx, `INSERT INTO events (tenant_id, title_en, starts_at, ends_at, public, public_key, deleted_at, cancelled_at)
			VALUES ($1, 'Other', now() + interval '2 hours', now() + interval '3 hours', $2, $3, CASE WHEN $4 THEN now() END, CASE WHEN $5 THEN now() END)`,
			f.b.tenant.ID, e.public, e.key, e.deleted, e.cancelled); err != nil {
			t.Fatal(err)
		}
	}

	// With no tenant, each function finds exactly what it is given, and
	// nothing for anything else.
	err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := gatheringsdb.New(tx)
		found, err := q.FindPublicEvent(ctx, b.key)
		if err != nil {
			return err
		}
		if found.TenantID != f.b.tenant.ID || found.EventID != b.eventID {
			t.Errorf("found %+v, want tenant B's event", found)
		}
		if _, err := q.FindPublicEvent(ctx, cancelled); err != nil {
			t.Errorf("a cancelled event's page: err = %v, want found", err)
		}
		for _, key := range []string{private, deleted, shiftKey(), "", "%", "ABCDEFGHJKMN", b.key + "x"} {
			if _, err := q.FindPublicEvent(ctx, key); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindPublicEvent(%q) err = %v, want no rows", key, err)
			}
		}
		rsvp, err := q.FindRsvpByToken(ctx, b.pendingHash)
		if err != nil {
			return err
		}
		if rsvp.TenantID != f.b.tenant.ID || rsvp.RsvpID != b.pendingID {
			t.Errorf("found %+v, want tenant B's answer", rsvp)
		}
		other := make([]byte, 32)
		_, _ = rand.Read(other)
		for _, hash := range [][]byte{other, b.pendingHash[:31], nil} {
			if _, err := q.FindRsvpByToken(ctx, hash); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindRsvpByToken(%x) err = %v, want no rows", hash, err)
			}
		}
		now := time.Now()
		soon, err := q.EventsStartingBetween(ctx, gatheringsdb.EventsStartingBetweenParams{FromAt: now, UntilAt: now.Add(36 * time.Hour)})
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, s := range soon {
			if s.TenantID == f.b.tenant.ID {
				ids = append(ids, s.EventID)
			}
		}
		if len(ids) != 2 || !slices.Contains(ids, b.eventID) {
			t.Errorf("events starting soon in tenant B = %v, want the seeded one and the private one", ids)
		}
		if got, err := q.EventsStartingBetween(ctx, gatheringsdb.EventsStartingBetweenParams{FromAt: now, UntilAt: now.Add(72 * time.Hour)}); err != nil || len(got) != 0 {
			t.Errorf("a window over two days = %v (%v), want nothing", got, err)
		}
		// The settings they use are cleared again, and writ_app sees
		// nothing by setting them itself.
		for _, name := range []string{"app.event_key", "app.event_rsvp_token_hash", "app.event_reminder_scan"} {
			var setting string
			if err := tx.QueryRow(ctx, "SELECT current_setting($1, true)", name).Scan(&setting); err != nil {
				return err
			}
			if setting != "" {
				t.Errorf("%s is left as %q", name, setting)
			}
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.event_key', $1, true), set_config('app.event_rsvp_token_hash', encode($2::bytea, 'hex'), true),
			set_config('app.event_reminder_scan', 'on', true)`, b.key, b.pendingHash); err != nil {
			return err
		}
		rows := visibleRows(t, tx)
		if rows["events"] != 0 || rows["event_rsvps"] != 0 {
			t.Errorf("writ_app sees %d events and %d answers by setting the lookup settings itself", rows["events"], rows["event_rsvps"])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
