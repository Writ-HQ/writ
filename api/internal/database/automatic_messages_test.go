package database_test

import (
	"crypto/rand"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

// automaticTables are the automatic messages' tables (migration 00049,
// decision 0051).
var automaticTables = []string{"automatic_messages", "automatic_sends"}

func TestTenantCannotReadOrWriteAnotherTenantsAutomaticMessages(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	// Each tenant has its welcome on, and has sent one to its person.
	type seeded struct {
		message, send uuid.UUID
		hash          []byte
	}
	seed := func(tenantID, personID uuid.UUID) seeded {
		t.Helper()
		s := seeded{hash: make([]byte, 32)}
		_, _ = rand.Read(s.hash)
		if err := db.Superuser.QueryRow(ctx, `INSERT INTO automatic_messages (tenant_id, kind, enabled, subject_en, body_en)
			VALUES ($1, 'welcome', true, 'Welcome', 'Hello') RETURNING id`, tenantID).Scan(&s.message); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx, `INSERT INTO automatic_sends (tenant_id, kind, occasion, person_id, email, language, unsubscribe_token_hash)
			VALUES ($1, 'welcome', 'signup:1', $2, 'alex@example.test', 'en', $3) RETURNING id`, tenantID, personID, s.hash).Scan(&s.send); err != nil {
			t.Fatal(err)
		}
		return s
	}
	seed(f.a.tenant.ID, f.a.person.ID)
	b := seed(f.b.tenant.ID, f.b.person.ID)

	t.Run("reads", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := messagingdb.New(tx)
			rows, err := q.ListAutomaticMessages(ctx)
			if err != nil {
				return err
			}
			if len(rows) != 1 || rows[0].TenantID != f.a.tenant.ID {
				t.Errorf("tenant A lists %+v, want only its own switch", rows)
			}
			if _, err := q.GetAutomaticSendForUpdate(ctx, b.send); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's send: err = %v, want no rows", err)
			}
			for _, table := range automaticTables {
				var n int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.b.tenant.ID).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("tenant A sees %d of tenant B's rows in %s", n, table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("updates", func(t *testing.T) {
		for _, table := range automaticTables {
			err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET updated_at = now() WHERE tenant_id = $1", f.b.tenant.ID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("tenant A changed %d of tenant B's rows in %s", tag.RowsAffected(), table)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("inserts into tenant B", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO automatic_messages (tenant_id, kind) VALUES ($1, 'case_quiet')", f.b.tenant.ID), insufficientPrivilege)
		requireSQLState(t, inA(t, `INSERT INTO automatic_sends (tenant_id, kind, occasion, person_id, email, language, unsubscribe_token_hash)
			VALUES ($1, 'welcome', 'x', $2, 'x@example.test', 'en', $3)`, f.b.tenant.ID, f.b.person.ID, make([]byte, 32)), insufficientPrivilege)
	})

	t.Run("moving tenant A's rows into tenant B", func(t *testing.T) {
		for _, table := range automaticTables {
			requireSQLState(t, inA(t, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
		}
	})

	t.Run("a send to tenant B's person", func(t *testing.T) {
		hash := make([]byte, 32)
		_, _ = rand.Read(hash)
		requireSQLState(t, inA(t, `INSERT INTO automatic_sends (tenant_id, kind, occasion, person_id, email, language, unsubscribe_token_hash)
			VALUES ($1, 'welcome', 'y', $2, 'x@example.test', 'en', $3)`, f.a.tenant.ID, f.b.person.ID, hash), "23503")
	})

	t.Run("no hard deletes", func(t *testing.T) {
		for _, table := range automaticTables {
			requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.a.tenant.ID), insufficientPrivilege)
		}
	})

	t.Run("a switch on needs its text, and a birthday its field", func(t *testing.T) {
		const checkViolation = "23514"
		requireSQLState(t, inA(t, "INSERT INTO automatic_messages (tenant_id, kind, enabled) VALUES ($1, 'birthday', true)", f.a.tenant.ID), checkViolation)
		requireSQLState(t, inA(t, `INSERT INTO automatic_messages (tenant_id, kind, enabled, subject_en, body_en)
			VALUES ($1, 'birthday', true, 'Happy birthday', 'Hello')`, f.a.tenant.ID), checkViolation)
		requireSQLState(t, inA(t, "INSERT INTO automatic_messages (tenant_id, kind, subject_en) VALUES ($1, 'birthday', 'No body')", f.a.tenant.ID), checkViolation)
	})

	t.Run("the lookups say no more than they must", func(t *testing.T) {
		for _, fn := range []string{"automatic_messages_on()", "find_automatic_unsubscribe(bytea)"} {
			var owner string
			var securityDefiner, appCanExecute, publicCanExecute bool
			var config []string
			err := db.Superuser.QueryRow(ctx, `
				SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
				       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
				       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
				FROM pg_proc p WHERE p.oid = $1::regprocedure`, "public."+fn,
			).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
			if err != nil {
				t.Fatal(err)
			}
			if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute ||
				!slices.Contains(config, "search_path=pg_catalog, pg_temp") {
				t.Errorf("%s: owner=%s security definer=%v writ_app=%v public=%v config=%v",
					fn, owner, securityDefiner, appCanExecute, publicCanExecute, config)
			}
		}
		err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
			q := messagingdb.New(tx)
			on, err := q.AutomaticMessagesOn(ctx)
			if err != nil {
				return err
			}
			var tenantsOn []uuid.UUID
			for _, row := range on {
				if row.Kind == "welcome" {
					tenantsOn = append(tenantsOn, row.TenantID)
				}
			}
			if !slices.Contains(tenantsOn, f.a.tenant.ID) || !slices.Contains(tenantsOn, f.b.tenant.ID) {
				t.Errorf("switches on = %+v, want both tenants' welcome", on)
			}
			row, err := q.FindAutomaticUnsubscribe(ctx, b.hash)
			if err != nil {
				return err
			}
			if row.TenantID != f.b.tenant.ID || row.SendID != b.send {
				t.Errorf("found %+v, want tenant B's send", row)
			}
			other := make([]byte, 32)
			_, _ = rand.Read(other)
			for _, hash := range [][]byte{other, b.hash[:31], nil} {
				if _, err := q.FindAutomaticUnsubscribe(ctx, hash); !errors.Is(err, pgx.ErrNoRows) {
					t.Errorf("FindAutomaticUnsubscribe(%x) err = %v, want no rows", hash, err)
				}
			}
			// Without the function, writ_app sees no tenant's rows, even with
			// the settings the functions use.
			for _, set := range []string{"SET LOCAL app.automatic_scan = 'on'", "SELECT set_config('app.unsubscribe_token_hash', encode($1::bytea, 'hex'), true)"} {
				var args []any
				if set != "SET LOCAL app.automatic_scan = 'on'" {
					args = []any{b.hash}
				}
				if _, err := tx.Exec(ctx, set, args...); err != nil {
					return err
				}
			}
			for _, table := range automaticTables {
				var n int
				if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("writ_app with no tenant sees %d rows of %s", n, table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}
