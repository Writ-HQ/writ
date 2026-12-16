package main

import (
	"context"
	"database/sql"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Writ-HQ/writ/api/db/migrations"
)

// Migration 00098 (decision 0090) deletes Stripe's rows, which only a
// development database can have, and keeps Helcim's. The test steps the
// database back to 00097, adds one of each, and migrates up again, so the
// down migration runs too.
func TestStripeRowsGoWithMigration98(t *testing.T) {
	ctx := t.Context()
	owner := stdlib.OpenDBFromPool(db.Owner)
	t.Cleanup(func() { _ = owner.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, owner, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 97); err != nil {
		t.Fatalf("down to 00097: %v", err)
	}
	t.Cleanup(func() {
		// t.Context is cancelled by the time cleanups run.
		if _, err := provider.Up(context.Background()); err != nil {
			t.Errorf("up after the test: %v", err)
		}
	})

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Superuser.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var tenant, user, stripe, helcim string
	scan := func(into *string, sql string, args ...any) {
		t.Helper()
		if err := db.Superuser.QueryRow(ctx, sql, args...).Scan(into); err != nil {
			t.Fatal(err)
		}
	}
	scan(&tenant, "INSERT INTO tenants (name, slug, kind) VALUES ('Example Group', 'example-stripe-removed', 'advocacy') RETURNING id")
	scan(&user, "INSERT INTO users (external_auth_id, email) VALUES ('idp|stripe-removed', 'stripe-removed@example.test') RETURNING id")
	scan(&stripe, `INSERT INTO payment_accounts (tenant_id, provider, provider_account_id, connected_by, charges_enabled, disconnected_at)
		VALUES ($1, 'stripe', 'acct_removed1', $2, true, now()) RETURNING id`, tenant, user)
	exec(`INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status, provider, checkout_session_id)
		VALUES ($1, $2, 'one_off', 1000, 'Spring appeal', 'paid', 'stripe', 'cs_removed1')`, tenant, stripe)
	exec("INSERT INTO payment_events (tenant_id, provider_event_id, type) VALUES ($1, 'evt_removed1', 'invoice.paid')", tenant)
	scan(&helcim, `INSERT INTO payment_accounts (tenant_id, provider, token_sealed, token_hint, connected_by)
		VALUES ($1, 'helcim', $2, 'a0b1', $3) RETURNING id`, tenant, make([]byte, 64), user)
	exec(`INSERT INTO payments (tenant_id, account_id, kind, amount_cents, description, status, provider, expires_at)
		VALUES ($1, $2, 'one_off', 2500, 'Donation', 'open', 'helcim', now() + interval '1 day')`, tenant, helcim)

	if _, err := provider.UpByOne(ctx); err != nil {
		t.Fatalf("up to 00098: %v", err)
	}
	var accounts, payments int
	if err := db.Superuser.QueryRow(ctx,
		"SELECT (SELECT count(*) FROM payment_accounts WHERE tenant_id = $1), (SELECT count(*) FROM payments WHERE tenant_id = $1)", tenant,
	).Scan(&accounts, &payments); err != nil {
		t.Fatal(err)
	}
	if accounts != 1 || payments != 1 {
		t.Errorf("after 00098: %d accounts, %d payments; want Helcim's one of each", accounts, payments)
	}
	var events sql.NullString
	if err := db.Superuser.QueryRow(ctx, "SELECT to_regclass('public.payment_events')::text").Scan(&events); err != nil || events.Valid {
		t.Errorf("payment_events is still there (%v)", err)
	}
}
