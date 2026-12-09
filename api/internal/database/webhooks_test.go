package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/webhooks/webhooksdb"
)

// seedWebhook adds an endpoint and one delivery to a tenant as the
// superuser and returns their ids.
func seedWebhook(t *testing.T, tenantID uuid.UUID) (uuid.UUID, uuid.UUID) {
	t.Helper()
	var endpoint, delivery uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO webhook_endpoints (tenant_id, url, events, secret_sealed) VALUES ($1, 'https://hooks.example.test/in', '{person.created}', '\\x01') RETURNING id",
		tenantID).Scan(&endpoint); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO webhook_deliveries (tenant_id, endpoint_id, event_type, occurred_at) VALUES ($1, $2, 'person.created', now()) RETURNING id",
		tenantID, endpoint).Scan(&delivery); err != nil {
		t.Fatal(err)
	}
	return endpoint, delivery
}

func TestTenantCannotReadOrWriteAnotherTenantsWebhooks(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, _ := seedWebhook(t, f.a.tenant.ID)
	b, bDelivery := seedWebhook(t, f.b.tenant.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		if _, err := q.GetAnyEndpoint(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's endpoint: err = %v", err)
		}
		rows, err := q.ListEndpoints(ctx, webhooksdb.ListEndpointsParams{PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].ID != a {
			t.Errorf("tenant A's endpoints = %v, want only its own", rows)
		}
		subscribed, err := q.SubscribedEndpoints(ctx, "person.created")
		if err != nil || len(subscribed) != 1 || subscribed[0] != a {
			t.Errorf("tenant A's subscribed endpoints = %v (%v)", subscribed, err)
		}
		if _, err := q.GetDeliveryForUpdate(ctx, bDelivery); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's delivery: err = %v", err)
		}
		if list, err := q.ListDeliveries(ctx, webhooksdb.ListDeliveriesParams{EndpointID: b, PageSize: 10}); err != nil || len(list) != 0 {
			t.Errorf("tenant A lists tenant B's deliveries: %v (%v)", list, err)
		}
		if n, err := q.DeleteEndpoint(ctx, b); err != nil || n != 0 {
			t.Errorf("tenant A removing tenant B's endpoint: %d rows (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A delivery for another tenant's endpoint names one the tenant does
	// not have.
	requireSQLState(t, inA(t, "INSERT INTO webhook_deliveries (tenant_id, endpoint_id, event_type, occurred_at) VALUES ($1, $2, 'person.created', now())",
		f.a.tenant.ID, b), "23503")
	requireSQLState(t, inA(t, "INSERT INTO webhook_deliveries (tenant_id, endpoint_id, event_type, occurred_at) VALUES ($1, $2, 'person.created', now())",
		f.b.tenant.ID, b), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO webhook_endpoints (tenant_id, url, events, secret_sealed) VALUES ($1, 'https://x.example.test', '{person.created}', '\\x01')",
		f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE webhook_endpoints SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM webhook_endpoints"), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM webhook_deliveries"), insufficientPrivilege)

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE webhook_endpoints SET url = 'ftp://x.example.test'",
		"UPDATE webhook_endpoints SET events = '{}'",
		"UPDATE webhook_endpoints SET description = E'two\\nlines'",
		"UPDATE webhook_deliveries SET status = 'lost'",
		"UPDATE webhook_deliveries SET error = 'something said by the endpoint'",
		"UPDATE webhook_deliveries SET data = '[]'",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
}

func TestWebhookPurge(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	endpoint, old := seedWebhook(t, f.a.tenant.ID)
	removed, removedDelivery := seedWebhook(t, f.a.tenant.ID)
	_, other := seedWebhook(t, f.b.tenant.ID)
	for _, sql := range []string{
		"UPDATE webhook_deliveries SET created_at = now() - interval '31 days' WHERE id IN ($1, $2, $3)",
	} {
		if _, err := db.Superuser.Exec(ctx, sql, old, removedDelivery, other); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Superuser.Exec(ctx, "UPDATE webhook_endpoints SET deleted_at = now() - interval '31 days' WHERE id = $1", removed); err != nil {
		t.Fatal(err)
	}
	err := database.WithPurge(ctx, db.Owner, f.a.tenant.ID, func(tx pgx.Tx) error {
		q := webhooksdb.New(tx)
		before := time.Now().Add(-30 * 24 * time.Hour)
		n, err := q.PurgeDeliveries(ctx, before)
		if err != nil || n != 2 {
			t.Errorf("purged %d deliveries (%v), want tenant A's 2", n, err)
		}
		n, err = q.PurgeEndpoints(ctx, &before)
		if err != nil || n != 1 {
			t.Errorf("purged %d endpoints (%v), want the removed one", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM webhook_endpoints WHERE id = $1", endpoint).Scan(&left); err != nil || left != 1 {
		t.Errorf("a live endpoint was purged: %d (%v)", left, err)
	}
	if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM webhook_deliveries WHERE id = $1", other).Scan(&left); err != nil || left != 1 {
		t.Errorf("tenant B's delivery was purged with tenant A's: %d (%v)", left, err)
	}
}
