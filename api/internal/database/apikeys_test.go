package database_test

import (
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apikeys/apikeysdb"
)

// seedAPIKey adds a key to a tenant as the superuser and returns its id
// and the hash of its made-up secret.
func seedAPIKey(t *testing.T, tenantID, userID uuid.UUID, extra string) (uuid.UUID, []byte) {
	t.Helper()
	h := sha256.Sum256([]byte(uuid.NewString()))
	var id uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO api_keys (tenant_id, user_id, name, role, prefix, secret_hash) VALUES ($1, $2, 'Example tool', 'staff', 'writ_abcdef', $3) RETURNING id",
		tenantID, userID, h[:]).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if extra != "" {
		if _, err := db.Superuser.Exec(t.Context(), "UPDATE api_keys SET "+extra+" WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
	}
	return id, h[:]
}

func TestTenantCannotReadOrWriteAnotherTenantsAPIKeys(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, _ := seedAPIKey(t, f.a.tenant.ID, f.a.user.ID, "")
	b, _ := seedAPIKey(t, f.b.tenant.ID, f.b.user.ID, "")
	if _, err := db.Superuser.Exec(ctx, "INSERT INTO api_key_uses (tenant_id, api_key_id, day, requests) VALUES ($1, $2, current_date, 5)", f.b.tenant.ID, b); err != nil {
		t.Fatal(err)
	}
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := apikeysdb.New(tx)
		if _, err := q.GetAPIKey(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's key: err = %v", err)
		}
		rows, err := q.ListAPIKeys(ctx, apikeysdb.ListAPIKeysParams{PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].ID != a {
			t.Errorf("tenant A's keys = %v, want only its own", rows)
		}
		uses, err := q.RequestsSince(ctx, apikeysdb.RequestsSinceParams{Ids: []uuid.UUID{a, b}, Since: time.Now().AddDate(0, 0, -30)})
		if err != nil || len(uses) != 0 {
			t.Errorf("tenant A sees tenant B's use: %v (%v)", uses, err)
		}
		if n, err := q.RevokeAPIKey(ctx, apikeysdb.RevokeAPIKeyParams{ID: b, RevokedBy: uuid.NullUUID{UUID: f.a.user.ID, Valid: true}}); err != nil || n != 0 {
			t.Errorf("tenant A revoking tenant B's key: %d rows (%v)", n, err)
		}
		if ok, err := q.APIKeyExists(ctx, b); err != nil || ok {
			t.Errorf("tenant A finds tenant B's key exists: %v (%v)", ok, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Counting a use of another tenant's key names a key the tenant does
	// not have.
	requireSQLState(t, inA(t, "INSERT INTO api_key_uses (tenant_id, api_key_id, day) VALUES ($1, $2, current_date)", f.a.tenant.ID, b), "23503")
	requireSQLState(t, inA(t, "INSERT INTO api_key_uses (tenant_id, api_key_id, day) VALUES ($1, $2, current_date)", f.b.tenant.ID, b), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO api_keys (tenant_id, user_id, name, role, prefix, secret_hash) VALUES ($1, $2, 'x', 'staff', 'writ_abcdef', $3)",
		f.b.tenant.ID, f.a.user.ID, make([]byte, 32)), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE api_keys SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM api_keys"), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM api_key_uses"), insufficientPrivilege)

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE api_keys SET role = 'owner'",
		"UPDATE api_keys SET name = ''",
		"UPDATE api_keys SET name = ' padded'",
		"UPDATE api_keys SET prefix = 'key_abcdef'",
		"UPDATE api_keys SET secret_hash = '\\x00'",
		"UPDATE api_keys SET revoked_by = user_id",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
}

func TestAPIKeyLookupIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.find_api_key(bytea)'::regprocedure`,
	).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
	if err != nil {
		t.Fatal(err)
	}
	if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
		t.Errorf("owner=%s security definer=%v writ_app execute=%v public execute=%v", owner, securityDefiner, appCanExecute, publicCanExecute)
	}
	if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
		t.Errorf("function settings = %v, want a fixed search_path", config)
	}

	f := newFixture(t)
	live, liveHash := seedAPIKey(t, f.b.tenant.ID, f.b.user.ID, "")
	_, revoked := seedAPIKey(t, f.b.tenant.ID, f.b.user.ID, "revoked_at = now()")
	_, expired := seedAPIKey(t, f.b.tenant.ID, f.b.user.ID, "expires_at = now() - interval '1 second'")
	_, later := seedAPIKey(t, f.b.tenant.ID, f.b.user.ID, "expires_at = now() + interval '1 day'")

	// The API looks keys up with no tenant or user set.
	q := apikeysdb.New(db.App)
	found, err := q.FindAPIKey(ctx, liveHash)
	if err != nil || found.ApiKeyID != live || found.TenantID != f.b.tenant.ID || found.UserID != f.b.user.ID || found.Role != "staff" {
		t.Errorf("found %+v (%v), want tenant B's key", found, err)
	}
	if _, err := q.FindAPIKey(ctx, later); err != nil {
		t.Errorf("a key not yet expired: %v", err)
	}
	other := sha256.Sum256([]byte("not a key"))
	for name, h := range map[string][]byte{"revoked": revoked, "expired": expired, "unknown": other[:], "short": {1, 2, 3}, "empty": {}} {
		if _, err := q.FindAPIKey(ctx, h); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s: err = %v, want no rows", name, err)
		}
	}
	// Setting the lookup's setting by hand shows writ_app nothing.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.api_key_hash', encode($1::bytea, 'hex'), true)", liveHash); err != nil {
			return err
		}
		if n := visibleRows(t, tx)["api_keys"]; n != 0 {
			t.Errorf("writ_app sees %d keys by setting the lookup setting itself", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
