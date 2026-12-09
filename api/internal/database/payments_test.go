package database_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
)

// paymentTables are the payments module's tables (migration 00055,
// decision 0057).
var paymentTables = []string{"payment_accounts", "payment_subscriptions", "payments", "payment_events"}

type seededPayments struct {
	account, subscription, payment, event uuid.UUID
	providerAccount                       string
}

// seedPayments gives a tenant an account, a monthly payment by its person
// and an event, written as the superuser.
func seedPayments(t *testing.T, tenantID, personID, userID uuid.UUID, suffix string) seededPayments {
	t.Helper()
	ctx := t.Context()
	s := seededPayments{providerAccount: "acct_test" + suffix}
	scan := func(into *uuid.UUID, sql string, args ...any) {
		t.Helper()
		if err := db.Superuser.QueryRow(ctx, sql, args...).Scan(into); err != nil {
			t.Fatal(err)
		}
	}
	scan(&s.account, "INSERT INTO payment_accounts (tenant_id, provider_account_id, connected_by, charges_enabled) VALUES ($1, $2, $3, true) RETURNING id",
		tenantID, s.providerAccount, userID)
	scan(&s.subscription, `INSERT INTO payment_subscriptions (tenant_id, account_id, person_id, provider_subscription_id, amount_cents)
		VALUES ($1, $2, $3, $4, 1000) RETURNING id`, tenantID, s.account, personID, "sub_test"+suffix)
	scan(&s.payment, `INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status, checkout_session_id,
		subscription_id, payer_name, payer_email, payment_intent_id)
		VALUES ($1, $2, $3, 'monthly', 1000, 'Monthly giving', 'paid', $4, $5, 'Alex Example', 'alex@example.test', $6) RETURNING id`,
		tenantID, s.account, personID, "cs_test"+suffix, s.subscription, "pi_test"+suffix)
	scan(&s.event, "INSERT INTO payment_events (tenant_id, provider_event_id, type, payload) VALUES ($1, $2, 'invoice.paid', '{}') RETURNING id",
		tenantID, "evt_test"+suffix)
	return s
}

func TestTenantCannotReadOrWriteAnotherTenantsPayments(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	a := seedPayments(t, f.a.tenant.ID, f.a.person.ID, f.a.user.ID, "a")
	b := seedPayments(t, f.b.tenant.ID, f.b.person.ID, f.b.user.ID, "b")

	t.Run("reads", func(t *testing.T) {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			q := paymentsdb.New(tx)
			if acct, err := q.GetConnectedAccount(ctx); err != nil || acct.ID != a.account {
				t.Errorf("tenant A's account = %v (%v)", acct.ID, err)
			}
			if _, err := q.GetPayment(ctx, b.payment); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's payment: err = %v", err)
			}
			if _, err := q.GetSubscriptionByProviderID(ctx, "sub_testb"); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's subscription: err = %v", err)
			}
			rows, err := q.ListPayments(ctx, paymentsdb.ListPaymentsParams{PageSize: 10})
			if err != nil {
				return err
			}
			if len(rows) != 1 || rows[0].ID != a.payment {
				t.Errorf("tenant A lists %d payments", len(rows))
			}
			for _, table := range paymentTables {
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
			q := paymentsdb.New(tx)
			if n, err := q.SetAccountStateByProviderID(ctx, paymentsdb.SetAccountStateByProviderIDParams{ProviderAccountID: b.providerAccount}); err != nil || n != 0 {
				t.Errorf("tenant A changing tenant B's account: %d rows, %v", n, err)
			}
			if n, err := q.CancelSubscription(ctx, "sub_testb"); err != nil || n != 0 {
				t.Errorf("tenant A cancelling tenant B's subscription: %d rows, %v", n, err)
			}
			pi := "pi_testb"
			if _, err := q.RecordRefund(ctx, paymentsdb.RecordRefundParams{RefundedCents: 100, PaymentIntentID: &pi}); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A refunding tenant B's payment: err = %v", err)
			}
			for _, table := range paymentTables {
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
			"payment_accounts": {"INSERT INTO payment_accounts (tenant_id, provider_account_id, connected_by) VALUES ($1, 'acct_other', $2)",
				[]any{f.b.tenant.ID, f.a.user.ID}},
			"payment_subscriptions": {"INSERT INTO payment_subscriptions (tenant_id, account_id, provider_subscription_id, amount_cents) VALUES ($1, $2, 'sub_other', 100)",
				[]any{f.b.tenant.ID, b.account}},
			"payments": {"INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status, checkout_session_id) VALUES ($1, $2, 'one_off', 100, 'x', 'open', 'cs_other')",
				[]any{f.b.tenant.ID, b.account}},
			"payment_events": {"INSERT INTO payment_events (tenant_id, provider_event_id, type) VALUES ($1, 'evt_other', 'x')",
				[]any{f.b.tenant.ID}},
		} {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, insert.sql, insert.args...), insufficientPrivilege)
			})
		}
	})

	t.Run("moving tenant A's rows into tenant B", func(t *testing.T) {
		for _, table := range paymentTables {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
			})
		}
	})

	t.Run("links to tenant B's rows", func(t *testing.T) {
		const foreignKeyViolation = "23503"
		for name, link := range map[string]struct {
			sql  string
			args []any
		}{
			"a payment on tenant B's account": {"INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status, checkout_session_id) VALUES ($1, $2, 'one_off', 100, 'x', 'open', 'cs_link1')",
				[]any{f.a.tenant.ID, b.account}},
			"a payment by tenant B's person": {"INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status, checkout_session_id) VALUES ($1, $2, $3, 'one_off', 100, 'x', 'open', 'cs_link2')",
				[]any{f.a.tenant.ID, a.account, f.b.person.ID}},
			"a payment of tenant B's subscription": {"INSERT INTO payments (tenant_id, account_id, subscription_id, kind, amount_cents, description, status, invoice_id) VALUES ($1, $2, $3, 'monthly', 100, 'x', 'paid', 'in_link3')",
				[]any{f.a.tenant.ID, a.account, b.subscription}},
		} {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, link.sql, link.args...), foreignKeyViolation)
			})
		}
	})

	t.Run("no hard deletes", func(t *testing.T) {
		for _, table := range paymentTables {
			t.Run(table, func(t *testing.T) {
				requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()+" WHERE tenant_id = $1", f.a.tenant.ID), insufficientPrivilege)
			})
		}
	})

	t.Run("one connected account at a time, and refunds within the amount", func(t *testing.T) {
		requireSQLState(t, inA(t, "INSERT INTO payment_accounts (tenant_id, provider_account_id, connected_by) VALUES ($1, 'acct_second', $2)",
			f.a.tenant.ID, f.a.user.ID), "23505")
		requireSQLState(t, inA(t, "UPDATE payments SET refunded_cents = amount_cents + 1"), "23514")
		// A worked event keeps no payload.
		requireSQLState(t, inA(t, "UPDATE payment_events SET processed_at = now()"), "23514")
	})

	t.Run("the lookup says only which workspace has an account", func(t *testing.T) {
		var owner string
		var securityDefiner, appCanExecute, publicCanExecute bool
		var config []string
		err := db.Superuser.QueryRow(ctx, `
			SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
			       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
			       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
			FROM pg_proc p WHERE p.oid = 'public.find_payment_account(text)'::regprocedure`,
		).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
		if err != nil {
			t.Fatal(err)
		}
		if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute || !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
			t.Errorf("owner=%s security definer=%v writ_app=%v public=%v config=%v", owner, securityDefiner, appCanExecute, publicCanExecute, config)
		}
		err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
			q := paymentsdb.New(tx)
			row, err := q.FindPaymentAccount(ctx, b.providerAccount)
			if err != nil {
				return err
			}
			if row.TenantID != f.b.tenant.ID || row.AccountID != b.account {
				t.Errorf("found %+v, want tenant B's account", row)
			}
			for _, id := range []string{"acct_nobody", "", "not an account", "acct_testb' OR true --"} {
				if _, err := q.FindPaymentAccount(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
					t.Errorf("FindPaymentAccount(%q) err = %v, want no rows", id, err)
				}
			}
			if _, err := tx.Exec(ctx, "SELECT set_config('app.payment_account', $1, true)", b.providerAccount); err != nil {
				return err
			}
			for _, table := range paymentTables {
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
