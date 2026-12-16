package database_test

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
)

// paymentTables are the payments module's tables (migrations 00055, 00095,
// 00097 and 00098, decisions 0057, 0088, 0089 and 0090).
var paymentTables = []string{"payment_accounts", "payment_subscriptions", "payments", "payment_checkouts"}

type seededPayments struct {
	// helcim is the connected Helcim account; open a payment link on it,
	// with an attempt to pay it; monthly a Helcim subscription, with its
	// first month and the second Helcim took.
	helcim, open, checkout, monthly, firstMonth, secondMonth uuid.UUID
}

// seedPayments gives a tenant a Helcim account, a payment link and an
// attempt to pay it, and monthly payments, written as the superuser.
func seedPayments(t *testing.T, tenantID, personID, userID uuid.UUID, suffix string) seededPayments {
	t.Helper()
	ctx := t.Context()
	var s seededPayments
	scan := func(into *uuid.UUID, sql string, args ...any) {
		t.Helper()
		if err := db.Superuser.QueryRow(ctx, sql, args...).Scan(into); err != nil {
			t.Fatal(err)
		}
	}
	scan(&s.helcim, `INSERT INTO payment_accounts (tenant_id, token_sealed, token_hint, connected_by)
		VALUES ($1, $2, 'a0b1', $3) RETURNING id`, tenantID, make([]byte, 64), userID)
	scan(&s.open, `INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status, language, expires_at)
		VALUES ($1, $2, 'one_off', 2500, 'Spring appeal', 'open', 'fr', now() + interval '1 day') RETURNING id`, tenantID, s.helcim)
	scan(&s.checkout, `INSERT INTO payment_checkouts (tenant_id, payment_id, account_id, invoice_number, payer_name, payer_email, expires_at)
		VALUES ($1, $2, $3, $4, 'Riley Example', 'riley@example.test', now() + interval '1 hour') RETURNING id`,
		tenantID, s.open, s.helcim, "WRIT-0000000000"+strings.ToUpper(hex.EncodeToString([]byte(suffix[:1]))))
	scan(&s.monthly, `INSERT INTO payment_subscriptions (tenant_id, account_id, person_id, provider_subscription_id, customer_code,
		starts_on, amount_cents, status) VALUES ($1, $2, $3, '9001', $4, current_date + 30, 1500, 'active') RETURNING id`,
		tenantID, s.helcim, personID, "WRIT-00000000000"+strings.ToUpper(suffix[:1]))
	scan(&s.firstMonth, `INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status, transaction_id,
		subscription_id, payer_name, payer_email, paid_at) VALUES ($1, $2, $3, 'monthly', 1500, 'Monthly giving', 'paid', $4, $5,
		'Alex Example', 'alex@example.test', now()) RETURNING id`,
		tenantID, s.helcim, personID, "1770163"+hex.EncodeToString([]byte(suffix[:1])), s.monthly)
	scan(&s.secondMonth, `INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status,
		subscription_id, subscription_payment, paid_at) VALUES ($1, $2, $3, 'monthly', 1500, 'Monthly giving', 'paid', $4, 1, now())
		RETURNING id`, tenantID, s.helcim, personID, s.monthly)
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
			if acct, err := q.GetConnectedAccount(ctx); err != nil || acct.ID != a.helcim {
				t.Errorf("tenant A's account = %v (%v)", acct.ID, err)
			}
			if _, err := q.GetAccount(ctx, b.helcim); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's account: err = %v", err)
			}
			if _, err := q.GetCheckout(ctx, b.checkout); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's attempt: err = %v", err)
			}
			if _, err := q.GetPaymentForUpdate(ctx, b.open); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's payment link: err = %v", err)
			}
			if _, err := q.GetPayment(ctx, b.firstMonth); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's payment: err = %v", err)
			}
			rows, err := q.ListPayments(ctx, paymentsdb.ListPaymentsParams{PageSize: 10})
			if err != nil {
				return err
			}
			if len(rows) != 3 || rows[0].ID != a.secondMonth || rows[1].ID != a.firstMonth || rows[2].ID != a.open {
				t.Errorf("tenant A lists %d payments", len(rows))
			}
			if _, err := q.GetSubscription(ctx, b.monthly); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A reading tenant B's monthly payments: err = %v", err)
			}
			if live, err := q.LiveHelcimSubscriptions(ctx); err != nil || len(live) != 1 || live[0].ID != a.monthly {
				t.Errorf("tenant A's live monthly payments = %+v, %v", live, err)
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
			if _, err := q.StopSubscription(ctx, paymentsdb.StopSubscriptionParams{ID: b.monthly}); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("tenant A stopping tenant B's monthly payments: err = %v", err)
			}
			if n, err := q.SubscriptionEndedInHelcim(ctx, b.monthly); err != nil || n != 0 {
				t.Errorf("tenant A cancelling tenant B's monthly payments: %d rows, %v", n, err)
			}
			transaction := "17701631"
			if n, err := q.PayPayment(ctx, paymentsdb.PayPaymentParams{TransactionID: &transaction, ID: b.open}); err != nil || n != 0 {
				t.Errorf("tenant A paying tenant B's link: %d rows, %v", n, err)
			}
			if n, err := q.FinishCheckout(ctx, paymentsdb.FinishCheckoutParams{TransactionID: &transaction, ID: b.checkout}); err != nil || n != 0 {
				t.Errorf("tenant A finishing tenant B's attempt: %d rows, %v", n, err)
			}
			if n, err := q.CloseCheckout(ctx, b.checkout); err != nil || n != 0 {
				t.Errorf("tenant A closing tenant B's attempt: %d rows, %v", n, err)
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
			"payment_accounts": {"INSERT INTO payment_accounts (tenant_id, token_sealed, token_hint, connected_by, disconnected_at) VALUES ($1, $2, 'c2d3', $3, now())",
				[]any{f.b.tenant.ID, make([]byte, 64), f.a.user.ID}},
			"payment_subscriptions": {"INSERT INTO payment_subscriptions (tenant_id, account_id, customer_code, starts_on, amount_cents, status) VALUES ($1, $2, 'WRIT-0000000000EE', current_date, 100, 'starting')",
				[]any{f.b.tenant.ID, b.helcim}},
			"payments": {"INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status) VALUES ($1, $2, 'one_off', 100, 'x', 'open')",
				[]any{f.b.tenant.ID, b.helcim}},
			"payment_checkouts": {"INSERT INTO payment_checkouts (tenant_id, payment_id, account_id, invoice_number, expires_at) VALUES ($1, $2, $3, 'WRIT-0000000000FF', now())",
				[]any{f.b.tenant.ID, b.open, b.helcim}},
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
			"a payment on tenant B's account": {"INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status) VALUES ($1, $2, 'one_off', 100, 'x', 'open')",
				[]any{f.a.tenant.ID, b.helcim}},
			"a payment by tenant B's person": {"INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status) VALUES ($1, $2, $3, 'one_off', 100, 'x', 'open')",
				[]any{f.a.tenant.ID, a.helcim, f.b.person.ID}},
			"a payment of tenant B's subscription": {"INSERT INTO payments (tenant_id, account_id, subscription_id, kind, amount_cents, description, status) VALUES ($1, $2, $3, 'monthly', 100, 'x', 'paid')",
				[]any{f.a.tenant.ID, a.helcim, b.monthly}},
			"an attempt at tenant B's payment": {"INSERT INTO payment_checkouts (tenant_id, payment_id, account_id, invoice_number, expires_at) VALUES ($1, $2, $3, 'WRIT-0000000000F1', now())",
				[]any{f.a.tenant.ID, b.open, a.helcim}},
			"an attempt on tenant B's account": {"INSERT INTO payment_checkouts (tenant_id, payment_id, account_id, invoice_number, expires_at) VALUES ($1, $2, $3, 'WRIT-0000000000F2', now())",
				[]any{f.a.tenant.ID, a.open, b.helcim}},
			"monthly payments on tenant B's account": {"INSERT INTO payment_subscriptions (tenant_id, account_id, customer_code, starts_on, amount_cents, status) VALUES ($1, $2, 'WRIT-0000000000ED', current_date, 100, 'starting')",
				[]any{f.a.tenant.ID, b.helcim}},
			"a month of tenant B's monthly payments": {"INSERT INTO payments (tenant_id, account_id, subscription_id, subscription_payment, kind, amount_cents, description, status) VALUES ($1, $2, $3, 7, 'monthly', 100, 'x', 'paid')",
				[]any{f.a.tenant.ID, a.helcim, b.monthly}},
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
		requireSQLState(t, inA(t, "INSERT INTO payment_accounts (tenant_id, token_sealed, token_hint, connected_by) VALUES ($1, $2, 'e4f5', $3)",
			f.a.tenant.ID, make([]byte, 64), f.a.user.ID), "23505")
		requireSQLState(t, inA(t, "UPDATE payments SET refunded_cents = amount_cents + 1"), "23514")
	})

	t.Run("rows keep their shape", func(t *testing.T) {
		const checkViolation, uniqueViolation = "23514", "23505"
		for name, c := range map[string]struct {
			sql   string
			args  []any
			state string
		}{
			"a connected account without its token": {"UPDATE payment_accounts SET token_sealed = NULL WHERE id = $1", []any{a.helcim}, checkViolation},
			"an account without its token hint":     {"UPDATE payment_accounts SET token_hint = NULL WHERE id = $1", []any{a.helcim}, "23502"},
			"a token hint of another shape":         {"UPDATE payment_accounts SET token_hint = 'a0b1c2' WHERE id = $1", []any{a.helcim}, checkViolation},
			"a transaction id of another shape":     {"UPDATE payments SET transaction_id = 'abc' WHERE id = $1", []any{a.open}, checkViolation},
			"an invoice number of another shape":    {"UPDATE payment_checkouts SET invoice_number = 'INV-1' WHERE id = $1", []any{a.checkout}, checkViolation},
			"finished without a transaction":        {"UPDATE payment_checkouts SET finished_at = now() WHERE id = $1", []any{a.checkout}, checkViolation},
			"finished and closed": {"UPDATE payment_checkouts SET finished_at = now(), transaction_id = '123', closed_at = now() WHERE id = $1",
				[]any{a.checkout}, checkViolation},
			"one transaction for two payments": {`INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status, transaction_id)
				VALUES ($1, $2, 'one_off', 100, 'x', 'paid', '17701631'), ($1, $2, 'one_off', 100, 'y', 'paid', '17701631')`,
				[]any{f.a.tenant.ID, a.helcim}, uniqueViolation},
			"an attempt's invoice number twice": {"INSERT INTO payment_checkouts (tenant_id, payment_id, account_id, invoice_number, expires_at) SELECT tenant_id, payment_id, account_id, invoice_number, expires_at FROM payment_checkouts WHERE id = $1",
				[]any{a.checkout}, uniqueViolation},
			// Monthly payments through Helcim (decision 0089).
			"active monthly payments without Helcim's id": {"UPDATE payment_subscriptions SET provider_subscription_id = NULL WHERE id = $1",
				[]any{a.monthly}, checkViolation},
			"a subscription id of another shape": {"UPDATE payment_subscriptions SET provider_subscription_id = 'sub_mixed' WHERE id = $1",
				[]any{a.monthly}, checkViolation},
			"monthly payments without a first day": {"UPDATE payment_subscriptions SET starts_on = NULL WHERE id = $1",
				[]any{a.monthly}, checkViolation},
			"monthly payments starting without a customer": {"UPDATE payment_subscriptions SET customer_code = NULL, provider_subscription_id = NULL, status = 'starting' WHERE id = $1",
				[]any{a.monthly}, checkViolation},
			"a stop Helcim must hear of while active": {"UPDATE payment_subscriptions SET stop_pending = true WHERE id = $1",
				[]any{a.monthly}, checkViolation},
			"cancelled without when": {"UPDATE payment_subscriptions SET status = 'cancelled' WHERE id = $1",
				[]any{a.monthly}, checkViolation},
			"a customer for two monthly payments": {`INSERT INTO payment_subscriptions (tenant_id, account_id, customer_code, starts_on, amount_cents, status)
				SELECT tenant_id, account_id, customer_code, starts_on, amount_cents, 'starting' FROM payment_subscriptions WHERE id = $1`,
				[]any{a.monthly}, uniqueViolation},
			"a month recorded twice": {`INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status, subscription_id, subscription_payment)
				SELECT tenant_id, account_id, kind, amount_cents, description, status, subscription_id, subscription_payment FROM payments WHERE id = $1`,
				[]any{a.secondMonth}, uniqueViolation},
			"a numbered month of a payment made once": {"UPDATE payments SET subscription_payment = 2 WHERE id = $1",
				[]any{a.open}, checkViolation},
		} {
			t.Run(name, func(t *testing.T) {
				requireSQLState(t, inA(t, c.sql, c.args...), c.state)
			})
		}
		// Disconnecting forgets the token, and keeps the hint.
		if err := inA(t, "UPDATE payment_accounts SET token_sealed = NULL, disconnected_at = now() WHERE id = $1", a.helcim); err != nil {
			t.Errorf("forgetting a token: %v", err)
		}
	})
}
