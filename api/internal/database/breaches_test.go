package database_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/breaches/breachesdb"
)

func TestTenantCannotReadOrWriteAnotherTenantsBreaches(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	seed := func(tenantID, userID uuid.UUID) (breach, export uuid.UUID) {
		t.Helper()
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO breaches (tenant_id, number, title, discovered_on, reported_by) VALUES ($1, 1, 'Lost laptop', current_date, $2) RETURNING id",
			tenantID, userID).Scan(&breach); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Superuser.Exec(ctx,
			"INSERT INTO breach_events (tenant_id, breach_id, actor_id, action) VALUES ($1, $2, $3, 'reported')",
			tenantID, breach, userID); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO exports (tenant_id, status, language, created_by) VALUES ($1, 'preparing', 'en', $2) RETURNING id",
			tenantID, userID).Scan(&export); err != nil {
			t.Fatal(err)
		}
		return breach, export
	}
	a, _ := seed(f.a.tenant.ID, f.a.user.ID)
	b, exportB := seed(f.b.tenant.ID, f.b.user.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := breachesdb.New(tx)
		if _, err := q.GetBreachForUpdate(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's breach: err = %v", err)
		}
		if ok, err := q.BreachExists(ctx, b); err != nil || ok {
			t.Errorf("tenant A finds tenant B's breach: %v (%v)", ok, err)
		}
		rows, err := q.ListBreaches(ctx, breachesdb.ListBreachesParams{PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].ID != a {
			t.Errorf("tenant A's breaches = %v, want only its own", rows)
		}
		// Numbers are per tenant: tenant B's breach does not count.
		if n, err := q.NextNumber(ctx); err != nil || n != 2 {
			t.Errorf("tenant A's next number = %d (%v), want 2", n, err)
		}
		if events, err := q.ListEvents(ctx, b); err != nil || len(events) != 0 {
			t.Errorf("tenant A reads tenant B's history: %v (%v)", events, err)
		}
		if _, err := q.SetStatus(ctx, breachesdb.SetStatusParams{ID: b, Status: "open"}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A changing tenant B's breach: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO breaches (tenant_id, number, title, discovered_on) VALUES ($1, 9, 'x', current_date)", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO breach_events (tenant_id, breach_id, action) VALUES ($1, $2, 'changed')", f.b.tenant.ID, b), insufficientPrivilege)
	// A tenant's breach names only its own exports, and its history only its
	// own breaches.
	requireSQLState(t, inA(t, "UPDATE breaches SET export_id = $1", exportB), "23503")
	requireSQLState(t, inA(t, "INSERT INTO breach_events (tenant_id, breach_id, action) VALUES ($1, $2, 'changed')", f.a.tenant.ID, b), "23503")
	requireSQLState(t, inA(t, "UPDATE breaches SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	// A breach record is kept: nobody but the owner role deletes it, and its
	// history is never changed.
	requireSQLState(t, inA(t, "DELETE FROM breaches"), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM breach_events"), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE breach_events SET action = 'closed'"), insufficientPrivilege)
	// The number is unique in a tenant.
	requireSQLState(t, inA(t, "INSERT INTO breaches (tenant_id, number, title, discovered_on) VALUES ($1, 1, 'x', current_date)", f.a.tenant.ID), "23505")

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE breaches SET title = ''",
		"UPDATE breaches SET title = ' padded'",
		"UPDATE breaches SET title = '" + strings.Repeat("a", 201) + "'",
		"UPDATE breaches SET circumstances = repeat('a', 5001)",
		"UPDATE breaches SET information = '{names,shoe_size}'",
		"UPDATE breaches SET notified_how = '{pigeon}'",
		"UPDATE breaches SET encrypted = 'maybe'",
		"UPDATE breaches SET sensitivity = 'extreme'",
		"UPDATE breaches SET commissioner = 'ontario'",
		"UPDATE breaches SET people_count = -1",
		"UPDATE breaches SET discovered_on = '1999-12-31'",
		"UPDATE breaches SET occurred_from = '2026-12-10', occurred_to = '2026-12-09'",
		"UPDATE breaches SET real_risk = true",
		"UPDATE breaches SET status = 'closed', closed_at = now()",
		"UPDATE breaches SET status = 'closed'",
		"UPDATE breaches SET status = 'lost'",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	if err := inA(t, "UPDATE breaches SET real_risk = false, assessed_at = now(), status = 'closed', closed_at = now(), information = '{names,health}'"); err != nil {
		t.Errorf("deciding and closing a breach: %v", err)
	}
}

func TestBreachNoticeIsAnAutomaticSend(t *testing.T) {
	f := newFixture(t)
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(),
			"INSERT INTO automatic_sends (tenant_id, kind, occasion, user_id, email, language) VALUES ($1, 'breach', 'breach:x', $2, 'owner@example.test', 'both')",
			f.a.tenant.ID, f.a.user.ID)
		return err
	})
	if err != nil {
		t.Errorf("recording a breach notice: %v", err)
	}
}
