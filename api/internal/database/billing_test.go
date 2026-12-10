package database_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

func TestTenantBillingIsLockedDown(t *testing.T) {
	ctx := t.Context()
	for _, fn := range []string{"public.set_tenant_billing(uuid, text, timestamptz, text)", "public.tenants_on_trial()"} {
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
	end := time.Now().Add(14 * 24 * time.Hour).UTC().Truncate(time.Microsecond)
	setBilling := func(userID, tenantID uuid.UUID, status string, endsAt *time.Time, reason string) (bool, error) {
		var found bool
		err := inUser(t, userID, func(tx pgx.Tx) error {
			var err error
			found, err = tenantsdb.New(tx).SetTenantBilling(ctx, tenantsdb.SetTenantBillingParams{
				TenantID: tenantID, Status: status, TrialEndsAt: endsAt, Reason: reason,
			})
			return err
		})
		return found, err
	}
	billingOf := func(tenantID uuid.UUID) (string, *time.Time) {
		var status string
		var endsAt *time.Time
		if err := db.Superuser.QueryRow(ctx, "SELECT billing_status, trial_ends_at FROM tenants WHERE id = $1", tenantID).Scan(&status, &endsAt); err != nil {
			t.Fatal(err)
		}
		return status, endsAt
	}

	t.Run("a tenant made before the trial is comped", func(t *testing.T) {
		if status, endsAt := billingOf(f.a.tenant.ID); status != "comped" || endsAt != nil {
			t.Errorf("billing = %s %v, want comped and no end", status, endsAt)
		}
	})

	t.Run("the application role cannot change it, even as the tenant's owner", func(t *testing.T) {
		for _, sql := range []string{
			"UPDATE tenants SET billing_status = 'trial', trial_ends_at = now() WHERE id = $1",
			"UPDATE tenants SET trial_ends_at = now() + interval '1 year' WHERE id = $1",
		} {
			err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, f.a.tenant.ID)
				return err
			})
			requireSQLState(t, err, insufficientPrivilege)
		}
		// Other changes still work.
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE tenants SET name = name WHERE id = $1", f.a.tenant.ID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a trial needs an end, and comped has none", func(t *testing.T) {
		_, err := db.Superuser.Exec(ctx, "UPDATE tenants SET billing_status = 'trial' WHERE id = $1", f.a.tenant.ID)
		requireSQLState(t, err, "23514")
	})

	t.Run("only a platform administrator may use set_tenant_billing", func(t *testing.T) {
		_, err := setBilling(f.a.user.ID, f.a.tenant.ID, "trial", &end, "Ticket 1042")
		requireSQLState(t, err, insufficientPrivilege)
	})

	admin := provisionUser(t)
	if _, err := db.Superuser.Exec(ctx, "UPDATE users SET platform_admin = true WHERE id = $1", admin.ID); err != nil {
		t.Fatal(err)
	}

	t.Run("a platform administrator sets a trial, and the tenant's log records it", func(t *testing.T) {
		found, err := setBilling(admin.ID, f.a.tenant.ID, "trial", &end, " Ticket 1042 ")
		if err != nil || !found {
			t.Fatalf("found = %v, err = %v", found, err)
		}
		if status, endsAt := billingOf(f.a.tenant.ID); status != "trial" || endsAt == nil || !endsAt.Equal(end) {
			t.Errorf("billing = %s %v, want trial until %v", status, endsAt, end)
		}
		if status, _ := billingOf(f.b.tenant.ID); status != "comped" {
			t.Errorf("the other tenant is %s", status)
		}
		var actor uuid.UUID
		var reason string
		err = db.Superuser.QueryRow(ctx, `SELECT actor_user_id, metadata->>'reason' FROM audit_log
			WHERE tenant_id = $1 AND action = 'tenant.billing_changed'`, f.a.tenant.ID).Scan(&actor, &reason)
		if err != nil {
			t.Fatal(err)
		}
		if actor != admin.ID || reason != "Ticket 1042" {
			t.Errorf("audit event by %v for %q", actor, reason)
		}
	})

	t.Run("it says nothing about a tenant that does not exist", func(t *testing.T) {
		found, err := setBilling(admin.ID, uuid.New(), "comped", nil, "Ticket 1042")
		if err != nil || found {
			t.Errorf("found = %v, err = %v", found, err)
		}
	})

	t.Run("it refuses a bad request", func(t *testing.T) {
		for name, c := range map[string]struct {
			status string
			endsAt *time.Time
			reason string
		}{
			"no reason":           {"comped", nil, " "},
			"a reason too long":   {"comped", nil, string(make([]byte, 201))},
			"a trial with no end": {"trial", nil, "Ticket"},
			"comped with an end":  {"comped", &end, "Ticket"},
			"another status":      {"paid", nil, "Ticket"},
		} {
			if _, err := setBilling(admin.ID, f.a.tenant.ID, c.status, c.endsAt, c.reason); err == nil {
				t.Errorf("%s: accepted", name)
			}
		}
	})

	t.Run("tenants_on_trial lists the trials, and only through the function", func(t *testing.T) {
		var trials []tenantsdb.TenantsOnTrialRow
		err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
			var err error
			trials, err = tenantsdb.New(tx).TenantsOnTrial(ctx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var mine *tenantsdb.TenantsOnTrialRow
		for i := range trials {
			if trials[i].TenantID == f.b.tenant.ID {
				t.Error("a comped tenant is listed")
			}
			if trials[i].TenantID == f.a.tenant.ID {
				mine = &trials[i]
			}
		}
		if mine == nil || !mine.TrialEndsAt.Equal(end) {
			t.Errorf("the trial = %+v, want it ending at %v", mine, end)
		}
		// The setting the function uses opens nothing to writ_app.
		var n int
		err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('app.trial_scan', 'on', true)"); err != nil {
				return err
			}
			return tx.QueryRow(ctx, "SELECT count(*) FROM tenants").Scan(&n)
		})
		if err != nil || n != 0 {
			t.Errorf("writ_app sees %d tenants with the setting on, err = %v", n, err)
		}
	})
}

func TestTenantCannotReadOrWriteAnotherTenantsTrialNotices(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t)
	end := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	record := func(tenantID uuid.UUID) (bool, error) {
		var fresh bool
		err := database.WithSystem(ctx, db.App, tenantID, func(tx pgx.Tx) error {
			_, err := tenantsdb.New(tx).RecordTrialNotice(ctx, tenantsdb.RecordTrialNoticeParams{Kind: "days_2", TrialEndsAt: end})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			fresh = err == nil
			return err
		})
		return fresh, err
	}
	if fresh, err := record(f.a.tenant.ID); err != nil || !fresh {
		t.Fatalf("first notice: fresh = %v, err = %v", fresh, err)
	}
	if fresh, err := record(f.a.tenant.ID); err != nil || fresh {
		t.Errorf("the same notice again: fresh = %v, err = %v", fresh, err)
	}
	// B's first notice of the same kind is its own.
	if fresh, err := record(f.b.tenant.ID); err != nil || !fresh {
		t.Errorf("the other tenant's notice: fresh = %v, err = %v", fresh, err)
	}

	err := inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM trial_notices WHERE tenant_id = $1", f.a.tenant.ID).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("B sees %d of A's notices", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO trial_notices (tenant_id, kind, trial_ends_at) VALUES ($1, 'ended', now())", f.a.tenant.ID)
		return err
	})
	requireSQLState(t, err, insufficientPrivilege)
	for _, sql := range []string{"UPDATE trial_notices SET kind = 'ended'", "DELETE FROM trial_notices"} {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
	}
}
