package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

// seedSendingDomain gives a tenant a sending domain as the superuser and
// returns its id.
func seedSendingDomain(t *testing.T, d *tenantData, domain, status string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO sending_domains (tenant_id, domain, local_part, status, expires_at, created_by) "+
			"VALUES ($1, $2, 'news', $3, now() + interval '72 hours', $4) RETURNING id",
		d.tenant.ID, domain, status, d.user.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTenantCannotReadOrWriteAnotherTenantsSendingDomain(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a := seedSendingDomain(t, &f.a, "office-a.example", "pending")
	b := seedSendingDomain(t, &f.b, "office-b.example", "pending")
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		if got, err := q.GetSendingDomain(ctx); err != nil || got.ID != a {
			t.Errorf("tenant A's own domain: %v, %v", got.ID, err)
		}
		if _, err := q.GetSendingDomainByID(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's domain: err = %v", err)
		}
		failure := "expired"
		if _, err := q.SendingDomainFailed(ctx, messagingdb.SendingDomainFailedParams{ID: b, Failure: &failure}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A failing tenant B's domain: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t,
		"INSERT INTO sending_domains (tenant_id, domain, local_part, status, created_by) VALUES ($1, 'x.example', 'news', 'preparing', $2)",
		f.b.tenant.ID, f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE sending_domains SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM sending_domains"), insufficientPrivilege)

	var untouched int
	if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM sending_domains WHERE id = $1 AND status = 'pending' AND tenant_id = $2", b, f.b.tenant.ID).Scan(&untouched); err != nil || untouched != 1 {
		t.Errorf("tenant B's domain was changed: %d (%v)", untouched, err)
	}

	// A domain is in one workspace at a time: the unique index sees past
	// row-level security, and says nothing more than that.
	requireSQLState(t, inA(t,
		"INSERT INTO sending_domains (tenant_id, domain, local_part, status, created_by) VALUES ($1, 'office-b.example', 'news', 'preparing', $2)",
		f.a.tenant.ID, f.a.user.ID), "23505")
	// A failed claim holds nothing.
	if _, err := db.Superuser.Exec(ctx, "UPDATE sending_domains SET status = 'failed', failure = 'expired' WHERE id = $1", b); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(ctx, "UPDATE sending_domains SET deleted_at = now() WHERE id = $1", a); err != nil {
		t.Fatal(err)
	}
	if err := inA(t,
		"INSERT INTO sending_domains (tenant_id, domain, local_part, status, created_by) VALUES ($1, 'office-b.example', 'news', 'preparing', $2)",
		f.a.tenant.ID, f.a.user.ID); err != nil {
		t.Errorf("claiming a domain whose claim failed: %v", err)
	}

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE sending_domains SET domain = 'Office.example'",
		"UPDATE sending_domains SET domain = 'localhost'",
		"UPDATE sending_domains SET local_part = 'a..b'",
		"UPDATE sending_domains SET local_part = E'a\\nb'",
		"UPDATE sending_domains SET status = 'failed'",
	} {
		if err := inA(t, sql); err == nil {
			t.Errorf("%s: accepted", sql)
		}
	}

	// The scan sees every tenant's due domains, ids only, and nothing
	// else of the table.
	if _, err := db.Superuser.Exec(ctx, "UPDATE sending_domains SET status = 'pending', failure = NULL, domain = 'office-b2.example' WHERE id = $1", b); err != nil {
		t.Fatal(err)
	}
	err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		due, err := messagingdb.New(tx).SendingDomainsDue(ctx, time.Now())
		if err != nil {
			return err
		}
		found := false
		for _, d := range due {
			found = found || (d.ID == b && d.TenantID == f.b.tenant.ID)
		}
		if !found {
			t.Errorf("the scan missed tenant B's pending domain: %v", due)
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM sending_domains").Scan(&n); err != nil || n != 0 {
			t.Errorf("with no tenant, the table showed %d rows (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
