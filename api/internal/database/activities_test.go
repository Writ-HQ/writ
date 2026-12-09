package database_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/activities/activitiesdb"
)

func TestTenantCannotReadOrWriteAnotherTenantsActivities(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	seed := func(tenantID, personID uuid.UUID) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO activities (tenant_id, person_id, kind, summary, occurred_at) VALUES ($1, $2, 'call', 'Asked about the garden', now()) RETURNING id",
			tenantID, personID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := seed(f.a.tenant.ID, f.a.person.ID), seed(f.b.tenant.ID, f.b.person.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := activitiesdb.New(tx)
		if _, err := q.GetActivityForUpdate(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's activity: err = %v", err)
		}
		rows, err := q.ListTimeline(ctx, activitiesdb.ListTimelineParams{PersonID: f.b.person.ID, PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 0 {
			t.Errorf("tenant A sees %d of tenant B's activities", len(rows))
		}
		if mine, err := q.ListTimeline(ctx, activitiesdb.ListTimelineParams{PersonID: f.a.person.ID, PageSize: 10}); err != nil || len(mine) != 1 || mine[0].ID != a {
			t.Errorf("tenant A's own = %v (%v)", mine, err)
		}
		if n, err := q.DeleteActivity(ctx, b); err != nil || n != 0 {
			t.Errorf("tenant A deleting tenant B's activity: %d rows (%v)", n, err)
		}
		if n, err := q.MovePersonActivities(ctx, activitiesdb.MovePersonActivitiesParams{FromPerson: f.b.person.ID, ToPerson: f.a.person.ID}); err != nil || n != 0 {
			t.Errorf("tenant A moving tenant B's activities: %d rows (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO activities (tenant_id, person_id, kind, summary, occurred_at) VALUES ($1, $2, 'call', 'x', now())",
		f.b.tenant.ID, f.b.person.ID), insufficientPrivilege)
	// A tenant's activity names only its own people.
	requireSQLState(t, inA(t, "INSERT INTO activities (tenant_id, person_id, kind, summary, occurred_at) VALUES ($1, $2, 'call', 'x', now())",
		f.a.tenant.ID, f.b.person.ID), "23503")
	requireSQLState(t, inA(t, "UPDATE activities SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM activities"), insufficientPrivilege)

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE activities SET kind = 'lunch'",
		"UPDATE activities SET summary = ''",
		"UPDATE activities SET summary = ' padded'",
		"UPDATE activities SET summary = 'two' || chr(10) || 'lines'",
		"UPDATE activities SET summary = '" + strings.Repeat("a", 201) + "'",
		"UPDATE activities SET details = repeat('a', 10001)",
		"UPDATE activities SET occurred_at = now() + interval '1 hour'",
		"UPDATE activities SET occurred_at = '1899-12-31T00:00:00Z'",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	if err := inA(t, "UPDATE activities SET details = $1, occurred_at = $2", "Line one\nLine two", time.Now().Add(-time.Hour)); err != nil {
		t.Errorf("details over several lines: %v", err)
	}
}
