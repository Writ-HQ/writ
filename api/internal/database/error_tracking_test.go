package database_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
)

// Writ's own error tracking (decision 0080): errors are platform-scoped,
// written only through record_error, grouped by fingerprint, kept at most
// 100 an hour a group, read and changed only by platform administrators,
// and deleted only by the purge.
func TestErrorTrackingIsLockedDown(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	admin := f.a.user.ID
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = $1", admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Superuser.Exec(context.Background(), "UPDATE users SET platform_admin = false WHERE id = $1", admin)
	})
	user := f.b.user.ID

	// An error of a type no other test uses.
	occurrence := errtrack.Occurrence{
		Service: errtrack.ServiceAPI,
		Captured: errreport.Captured{
			Level: errreport.LevelError, Type: "*test.Error" + randomSuffix(),
			Frames: []errreport.Frame{{Function: "contacts.(*Handler).ListPeople", File: "internal/contacts/handler.go", Line: 40, InApp: true}},
		},
		Route: "GET /v1/tenants/{tenant_id}/people", Release: "test", Environment: "test", Status: 500,
		TenantID: f.a.tenant.ID, UserID: f.a.user.ID,
	}
	group, err := errtrack.Record(ctx, db.App, occurrence)
	if err != nil {
		t.Fatal(err)
	}
	again, err := errtrack.Record(ctx, db.App, occurrence)
	if err != nil {
		t.Fatal(err)
	}
	if again != group {
		t.Fatalf("the same error made two groups: %v and %v", group, again)
	}

	t.Run("anyone but an administrator sees nothing and changes nothing", func(t *testing.T) {
		err := inUser(t, user, func(tx pgx.Tx) error {
			groups, err := errtrack.Groups(ctx, tx, time.Now(), errtrack.Filter{}, nil, 100)
			if err != nil {
				return err
			}
			if len(groups) != 0 {
				t.Errorf("someone not an administrator sees %d errors", len(groups))
			}
			if _, err := errtrack.SetStatus(ctx, tx, group, errtrack.StatusIgnored); !errors.Is(err, errtrack.ErrNoSuchGroup) {
				t.Errorf("changing a status: %v, want ErrNoSuchGroup", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("an administrator reads the error and its occurrences", func(t *testing.T) {
		err := inUser(t, admin, func(tx pgx.Tx) error {
			g, err := errtrack.GroupByID(ctx, tx, time.Now(), group)
			if err != nil {
				return err
			}
			if g.Occurrences != 2 || g.LastDay != 2 || g.Status != errtrack.StatusOpen || g.Type != occurrence.Captured.Type || g.Route != occurrence.Route {
				t.Errorf("group = %+v", g)
			}
			events, err := errtrack.Events(ctx, tx, group, 10)
			if err != nil {
				return err
			}
			if len(events) != 2 {
				t.Fatalf("%d occurrences, want 2", len(events))
			}
			e := events[0]
			if e.TenantID != f.a.tenant.ID || e.UserID != f.a.user.ID || e.Status != 500 || len(e.Frames) != 1 || e.Frames[0].Line != 40 {
				t.Errorf("occurrence = %+v", e)
			}
			if _, err := errtrack.GroupByID(ctx, tx, time.Now(), uuid.New()); !errors.Is(err, errtrack.ErrNoSuchGroup) {
				t.Errorf("an unknown error: %v, want ErrNoSuchGroup", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a resolved error opens again when it happens again", func(t *testing.T) {
		err := inUser(t, admin, func(tx pgx.Tx) error {
			c, err := errtrack.SetStatus(ctx, tx, group, errtrack.StatusResolved)
			if err == nil && (c.Was != errtrack.StatusOpen || c.Type != occurrence.Captured.Type) {
				t.Errorf("change = %+v, want from open, with the type", c)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := errtrack.Record(ctx, db.App, occurrence); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := db.Superuser.QueryRow(ctx, "SELECT status FROM error_groups WHERE id = $1", group).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != errtrack.StatusOpen {
			t.Errorf("status = %q, want open", status)
		}
	})

	t.Run("an ignored error stays ignored", func(t *testing.T) {
		err := inUser(t, admin, func(tx pgx.Tx) error {
			_, err := errtrack.SetStatus(ctx, tx, group, errtrack.StatusIgnored)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := errtrack.Record(ctx, db.App, occurrence); err != nil {
			t.Fatal(err)
		}
		var status string
		if err := db.Superuser.QueryRow(ctx, "SELECT status FROM error_groups WHERE id = $1", group).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != errtrack.StatusIgnored {
			t.Errorf("status = %q, want ignored", status)
		}
	})

	t.Run("at most 100 occurrences an hour are kept, and all counted", func(t *testing.T) {
		storm := occurrence
		storm.Captured.Type += ".storm"
		var id uuid.UUID
		for range 105 {
			if id, err = errtrack.Record(ctx, db.App, storm); err != nil {
				t.Fatal(err)
			}
		}
		var kept, counted int64
		if err := db.Superuser.QueryRow(ctx,
			"SELECT (SELECT count(*) FROM error_events WHERE group_id = $1), occurrences FROM error_groups WHERE id = $1", id).Scan(&kept, &counted); err != nil {
			t.Fatal(err)
		}
		if kept != 100 || counted != 105 {
			t.Errorf("kept %d and counted %d, want 100 and 105", kept, counted)
		}
	})

	t.Run("nobody writes the tables directly", func(t *testing.T) {
		for _, q := range []string{
			"INSERT INTO error_groups (fingerprint, service, level, error_type) VALUES (sha256('x'), 'api', 'error', $1::text)",
			"INSERT INTO error_events (group_id) VALUES ($1)",
			"DELETE FROM error_events WHERE group_id = $1",
			"DELETE FROM error_groups WHERE id = $1",
			"UPDATE error_events SET release = 'changed' WHERE group_id = $1",
			"UPDATE error_groups SET occurrences = 1 WHERE id = $1",
		} {
			err := inUser(t, admin, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, q, group)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		}
		for _, q := range []string{
			"INSERT INTO error_groups (fingerprint, service, level, error_type) VALUES (sha256('x'), 'api', 'error', $1::text)",
			"UPDATE error_groups SET occurrences = 1 WHERE id = $1",
		} {
			err := pgx.BeginFunc(ctx, db.Owner, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, q, group)
				if err == nil && tag.RowsAffected() == 0 {
					return errNothingChanged
				}
				return err
			})
			if err == nil {
				t.Errorf("%s: the owner wrote outside record_error", q)
			}
		}
		// Even the purge does not change an occurrence.
		err := database.WithPurge(ctx, db.Owner, uuid.Nil, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE error_events SET release = 'changed' WHERE group_id = $1", group)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	})

	t.Run("each error is alerted once, again when it comes back, never when ignored", func(t *testing.T) {
		alerted := func() map[uuid.UUID]bool {
			t.Helper()
			out := map[uuid.UUID]bool{}
			err := pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
				alerts, err := errtrack.TakeAlerts(ctx, tx)
				for _, a := range alerts {
					out[a.ID] = a.Reopened
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		fresh := occurrence
		fresh.Captured.Type += ".alert"
		id, err := errtrack.Record(ctx, db.App, fresh)
		if err != nil {
			t.Fatal(err)
		}
		if reopened, ok := alerted()[id]; !ok || reopened {
			t.Fatalf("a new error: alerted %v, reopened %v; want alerted as new", ok, reopened)
		}
		if _, ok := alerted()[id]; ok {
			t.Error("an error was alerted twice")
		}
		if _, err := errtrack.Record(ctx, db.App, fresh); err != nil {
			t.Fatal(err)
		}
		if _, ok := alerted()[id]; ok {
			t.Error("an open error happening again was alerted again")
		}

		setStatus := func(status string) {
			t.Helper()
			if err := inUser(t, admin, func(tx pgx.Tx) error {
				_, err := errtrack.SetStatus(ctx, tx, id, status)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		setStatus(errtrack.StatusResolved)
		if _, err := errtrack.Record(ctx, db.App, fresh); err != nil {
			t.Fatal(err)
		}
		if reopened, ok := alerted()[id]; !ok || !reopened {
			t.Errorf("a reopened error: alerted %v, reopened %v; want alerted as back", ok, reopened)
		}

		setStatus(errtrack.StatusResolved)
		setStatus(errtrack.StatusIgnored)
		if _, err := errtrack.Record(ctx, db.App, fresh); err != nil {
			t.Fatal(err)
		}
		if _, ok := alerted()[id]; ok {
			t.Error("an ignored error was alerted")
		}

		// A rolled-back transaction leaves an error to alert.
		other := occurrence
		other.Captured.Type += ".rollback"
		otherID, err := errtrack.Record(ctx, db.App, other)
		if err != nil {
			t.Fatal(err)
		}
		_ = pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
			if _, err := errtrack.TakeAlerts(ctx, tx); err != nil {
				return err
			}
			return errNothingChanged
		})
		if _, ok := alerted()[otherID]; !ok {
			t.Error("an alert lost to a rolled-back send was not taken again")
		}
	})

	t.Run("alerts go to platform administrators whose accounts work", func(t *testing.T) {
		ids := func() []uuid.UUID {
			t.Helper()
			var out []uuid.UUID
			err := pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
				var err error
				out, err = errtrack.AdminIDs(ctx, tx)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		if got := ids(); !slices.Contains(got, admin) || slices.Contains(got, user) {
			t.Errorf("admins = %v, want %v and not %v", got, admin, user)
		}
		if _, err := db.Superuser.Exec(ctx, "UPDATE users SET disabled_at = now() WHERE id = $1", admin); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = db.Superuser.Exec(context.Background(), "UPDATE users SET disabled_at = NULL WHERE id = $1", admin)
		})
		if slices.Contains(ids(), admin) {
			t.Error("a locked administrator is alerted")
		}
	})

	t.Run("the purge removes occurrences older than 90 days, then their errors", func(t *testing.T) {
		old := occurrence
		old.Captured.Type += ".old"
		id, err := errtrack.Record(ctx, db.App, old)
		if err != nil {
			t.Fatal(err)
		}
		// Age it past the guard, as only a superuser can.
		err = pgx.BeginFunc(ctx, db.Superuser, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE error_events SET occurred_at = now() - interval '100 days' WHERE group_id = $1", id); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "UPDATE error_groups SET last_seen_at = now() - interval '100 days' WHERE id = $1", id)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		err = database.WithPurge(ctx, db.Owner, uuid.Nil, func(tx pgx.Tx) error {
			events, groups, err := errtrack.Purge(ctx, tx, time.Now().Add(-errtrack.Kept))
			if err == nil && (events < 1 || groups < 1) {
				t.Errorf("purged %d occurrences and %d errors, want at least 1 of each", events, groups)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var left int64
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM error_groups WHERE id = ANY($1)", []uuid.UUID{id, group}).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left != 1 {
			t.Errorf("%d errors left, want only the recent one", left)
		}
	})
}

var errNothingChanged = errors.New("nothing changed")
