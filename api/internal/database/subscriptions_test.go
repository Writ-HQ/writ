package database_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// subscriptionTables are the billing module's tables (migrations 00072
// and 00094, decisions 0065 and 0087): subscriptions to Writ itself.
var subscriptionTables = []string{"billing_customers", "billing_subscriptions", "billing_checkouts"}

// seedSubscription gives a tenant a customer, a subscription and a
// finished card check, written as the superuser.
func seedSubscription(t *testing.T, tenantID, userID uuid.UUID, suffix string) {
	t.Helper()
	ctx := t.Context()
	for _, insert := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO billing_customers (tenant_id, provider_customer_id, created_by) VALUES ($1, $2, $3)",
			[]any{tenantID, "CSTtest" + suffix, userID}},
		{`INSERT INTO billing_subscriptions (tenant_id, provider_subscription_id, status, provider_status, plan, state_at)
			VALUES ($1, $2, 'active', 'active', 'monthly', now())`, []any{tenantID, "5550" + suffix}},
		{`INSERT INTO billing_checkouts (tenant_id, purpose, plan, created_by, expires_at, finished_at, transaction_id)
			VALUES ($1, 'subscribe', 'monthly', $2, now() + interval '1 hour', now(), $3)`, []any{tenantID, userID, "1770" + suffix}},
	} {
		if _, err := db.Superuser.Exec(ctx, insert.sql, insert.args...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTenantCannotReadOrWriteAnotherTenantsSubscription(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	seedSubscription(t, f.a.tenant.ID, f.a.user.ID, "a")
	seedSubscription(t, f.b.tenant.ID, f.b.user.ID, "b")

	t.Run("reads", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := billingdb.New(tx)
			if c, err := q.GetCustomer(ctx); err != nil || c.ProviderCustomerID != "CSTtesta" {
				t.Errorf("tenant A's customer = %q (%v)", c.ProviderCustomerID, err)
			}
			if _, err := q.GetSubscriptionForUpdate(ctx, "5550b"); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's subscription: err = %v", err)
			}
			subs, err := q.ListSubscriptions(ctx)
			if err != nil {
				return err
			}
			if len(subs) != 1 || subs[0].ProviderSubscriptionID != "5550a" {
				t.Errorf("tenant A lists %d subscriptions", len(subs))
			}
			for _, table := range subscriptionTables {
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
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			for _, table := range subscriptionTables {
				tag, err := tx.Exec(ctx, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET updated_at = now() WHERE tenant_id = $1", f.b.tenant.ID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("tenant A changed %d of tenant B's rows in %s", tag.RowsAffected(), table)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("inserts into tenant B", func(t *testing.T) {
		for table, insert := range map[string]struct {
			sql  string
			args []any
		}{
			"billing_customers": {"INSERT INTO billing_customers (tenant_id, provider_customer_id, created_by) VALUES ($1, 'CSTother', $2)",
				[]any{f.b.tenant.ID, f.a.user.ID}},
			"billing_subscriptions": {`INSERT INTO billing_subscriptions (tenant_id, provider_subscription_id, status, provider_status, state_at)
				VALUES ($1, '5559', 'active', 'active', now())`, []any{f.b.tenant.ID}},
			"billing_checkouts": {`INSERT INTO billing_checkouts (tenant_id, purpose, created_by, expires_at)
				VALUES ($1, 'card', $2, now() + interval '1 hour')`, []any{f.b.tenant.ID, f.a.user.ID}},
		} {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, insert.sql, insert.args...), insufficientPrivilege)
			})
		}
	})

	t.Run("moving tenant A's rows into tenant B", func(t *testing.T) {
		for _, table := range subscriptionTables {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
			})
		}
	})

	t.Run("no hard deletes", func(t *testing.T) {
		for _, table := range subscriptionTables {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.a.tenant.ID), insufficientPrivilege)
			})
		}
	})

	t.Run("one customer per tenant, a transaction finishes one card check, and the shapes hold", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO billing_customers (tenant_id, provider_customer_id, created_by) VALUES ($1, 'CSTsecond', $2)",
			f.a.tenant.ID, f.a.user.ID), "23505")
		requireSQLState(t, inA(t, `INSERT INTO billing_checkouts (tenant_id, purpose, plan, created_by, expires_at, finished_at, transaction_id)
			VALUES ($1, 'subscribe', 'yearly', $2, now() + interval '1 hour', now(), '1770a')`, f.a.tenant.ID, f.a.user.ID), "23505")
		for name, insert := range map[string]string{
			"a subscription check without a plan": `INSERT INTO billing_checkouts (tenant_id, purpose, created_by, expires_at)
				VALUES ($1, 'subscribe', $2, now())`,
			"a card check with a plan": `INSERT INTO billing_checkouts (tenant_id, purpose, plan, created_by, expires_at)
				VALUES ($1, 'card', 'monthly', $2, now())`,
			"finished without a transaction": `INSERT INTO billing_checkouts (tenant_id, purpose, created_by, expires_at, finished_at)
				VALUES ($1, 'card', $2, now(), now())`,
		} {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, insert, f.a.tenant.ID, f.a.user.ID), "23514")
			})
		}
		requireSQLState(t, inA(t, "UPDATE billing_customers SET card_last4 = '12345'"), "23514")
		requireSQLState(t, inA(t, "UPDATE billing_customers SET provider_customer_id = 'not a code'"), "23514")
	})

	t.Run("the lookup says only which workspace has a customer", func(t *testing.T) {
		requireLockedDown(t, "public.find_billing_customer(text)")
		find := func(customer string) (uuid.UUID, error) {
			var tenant uuid.UUID
			err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
				var err error
				tenant, err = billingdb.New(tx).FindCustomer(ctx, customer)
				return err
			})
			return tenant, err
		}
		if tenant, err := find("CSTtestb"); err != nil || tenant != f.b.tenant.ID {
			t.Errorf("find(CSTtestb) = %v, %v", tenant, err)
		}
		for _, customer := range []string{"CSTunknown", "not a customer", ""} {
			if _, err := find(customer); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("find(%q): err = %v", customer, err)
			}
		}
		// The setting the function uses opens nothing to writ_app.
		var n int
		err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('app.billing_customer', 'CSTtestb', true)"); err != nil {
				return err
			}
			return tx.QueryRow(ctx, "SELECT count(*) FROM billing_customers").Scan(&n)
		})
		if err != nil || n != 0 {
			t.Errorf("writ_app sees %d customers with the setting on, err = %v", n, err)
		}
	})
}

// requireLockedDown checks a SECURITY DEFINER function: writ_owner's, with
// a fixed search_path, which writ_app may call and PUBLIC may not.
func requireLockedDown(t *testing.T, fn string) {
	t.Helper()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(t.Context(), `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p WHERE p.oid = $1::regprocedure`, fn,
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

func TestSubscriptionStatusIsLockedDown(t *testing.T) {
	requireLockedDown(t, "public.set_tenant_subscription(text, timestamptz)")
	f := newFixture(t)
	ctx := t.Context()
	grace := time.Now().Add(14 * 24 * time.Hour).UTC().Truncate(time.Microsecond)
	set := func(tenantID uuid.UUID, status string, graceEndsAt *time.Time) (bool, error) {
		var changed bool
		err := database.WithSystem(ctx, db.App, tenantID, func(tx pgx.Tx) error {
			var err error
			changed, err = tenantsdb.New(tx).SetTenantSubscription(ctx, tenantsdb.SetTenantSubscriptionParams{Status: status, GraceEndsAt: graceEndsAt})
			return err
		})
		return changed, err
	}
	billingOf := func(tenantID uuid.UUID) (status string, trialEndsAt, graceEndsAt *time.Time) {
		t.Helper()
		err := db.Superuser.QueryRow(ctx, "SELECT billing_status, trial_ends_at, grace_ends_at FROM tenants WHERE id = $1", tenantID).
			Scan(&status, &trialEndsAt, &graceEndsAt)
		if err != nil {
			t.Fatal(err)
		}
		return status, trialEndsAt, graceEndsAt
	}
	onTrial := func(tenantID uuid.UUID) {
		t.Helper()
		if _, err := db.Superuser.Exec(ctx, "UPDATE tenants SET billing_status = 'trial', trial_ends_at = now() + interval '3 days' WHERE id = $1", tenantID); err != nil {
			t.Fatal(err)
		}
	}
	onTrial(f.a.tenant.ID)
	onTrial(f.b.tenant.ID)

	t.Run("the application role cannot set a grace period itself", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE tenants SET grace_ends_at = now() + interval '1 year' WHERE id = $1", f.a.tenant.ID)
			return err
		})
		requireSQLState(t, err, insufficientPrivilege)
		_, err = db.Superuser.Exec(ctx, "UPDATE tenants SET billing_status = 'past_due', trial_ends_at = NULL WHERE id = $1", f.a.tenant.ID)
		requireSQLState(t, err, "23514")
	})

	t.Run("it never sets comped or a trial, and past due needs a grace", func(t *testing.T) {
		for name, c := range map[string]struct {
			status string
			grace  *time.Time
		}{
			"comped":             {"comped", nil},
			"a trial":            {"trial", nil},
			"past due, no grace": {"past_due", nil},
			"active with grace":  {"active", &grace},
			"another status":     {"paid", nil},
		} {
			t.Run(name, func(t *testing.T) {
				_, err := set(f.a.tenant.ID, c.status, c.grace)
				requireSQLState(t, err, "23514")
			})
		}
	})

	t.Run("active keeps the trial's end, for the tenant of the transaction only", func(t *testing.T) {
		if changed, err := set(f.a.tenant.ID, "active", nil); err != nil || !changed {
			t.Fatalf("changed = %v, err = %v", changed, err)
		}
		if status, trialEnd, graceEnd := billingOf(f.a.tenant.ID); status != "active" || trialEnd == nil || graceEnd != nil {
			t.Errorf("billing = %s %v %v", status, trialEnd, graceEnd)
		}
		if status, _, _ := billingOf(f.b.tenant.ID); status != "trial" {
			t.Errorf("tenant B is %s", status)
		}
		if changed, err := set(f.a.tenant.ID, "active", nil); err != nil || changed {
			t.Errorf("again: changed = %v, err = %v", changed, err)
		}
	})

	t.Run("past due keeps the grace it was first given", func(t *testing.T) {
		if changed, err := set(f.a.tenant.ID, "past_due", &grace); err != nil || !changed {
			t.Fatalf("changed = %v, err = %v", changed, err)
		}
		later := grace.Add(24 * time.Hour)
		if changed, err := set(f.a.tenant.ID, "past_due", &later); err != nil || changed {
			t.Errorf("again: changed = %v, err = %v", changed, err)
		}
		if status, _, graceEnd := billingOf(f.a.tenant.ID); status != "past_due" || graceEnd == nil || !graceEnd.Equal(grace) {
			t.Errorf("billing = %s, grace until %v, want %v", status, graceEnd, grace)
		}
	})

	t.Run("ended before the trial's end is the trial again", func(t *testing.T) {
		if changed, err := set(f.a.tenant.ID, "ended", nil); err != nil || !changed {
			t.Fatalf("changed = %v, err = %v", changed, err)
		}
		if status, trialEnd, graceEnd := billingOf(f.a.tenant.ID); status != "trial" || trialEnd == nil || graceEnd != nil {
			t.Errorf("billing = %s, trial until %v, grace until %v", status, trialEnd, graceEnd)
		}
	})

	t.Run("ended after the trial's end is ended", func(t *testing.T) {
		if changed, err := set(f.a.tenant.ID, "active", nil); err != nil || !changed {
			t.Fatalf("active: changed = %v, err = %v", changed, err)
		}
		if _, err := db.Superuser.Exec(ctx, "UPDATE tenants SET trial_ends_at = now() - interval '1 day' WHERE id = $1", f.a.tenant.ID); err != nil {
			t.Fatal(err)
		}
		if changed, err := set(f.a.tenant.ID, "ended", nil); err != nil || !changed {
			t.Fatalf("changed = %v, err = %v", changed, err)
		}
		if status, _, graceEnd := billingOf(f.a.tenant.ID); status != "ended" || graceEnd != nil {
			t.Errorf("billing = %s, grace until %v", status, graceEnd)
		}
	})

	t.Run("a comped tenant is not changed", func(t *testing.T) {
		if _, err := db.Superuser.Exec(ctx, "UPDATE tenants SET billing_status = 'comped', trial_ends_at = NULL WHERE id = $1", f.b.tenant.ID); err != nil {
			t.Fatal(err)
		}
		if changed, err := set(f.b.tenant.ID, "ended", nil); err != nil || changed {
			t.Errorf("changed = %v, err = %v", changed, err)
		}
		if status, _, _ := billingOf(f.b.tenant.ID); status != "comped" {
			t.Errorf("status = %s", status)
		}
	})

	t.Run("with no tenant it changes nothing", func(t *testing.T) {
		if changed, err := set(uuid.Nil, "active", nil); err != nil || changed {
			t.Errorf("changed = %v, err = %v", changed, err)
		}
	})
}
