package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/memberships/membershipsdb"
)

func TestTenantCannotReadOrWriteAnotherTenantsMemberships(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	type seeded struct{ typeID, membershipID, termID, cancellationID uuid.UUID }
	seed := func(tenantID, personID uuid.UUID) seeded {
		t.Helper()
		var s seeded
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO membership_types (tenant_id, name_en, term_months, price_cents) VALUES ($1, 'Annual', 12, 2500) RETURNING id",
			tenantID).Scan(&s.typeID); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO person_memberships (tenant_id, person_id, type_id, joined_on, ends_on) VALUES ($1, $2, $3, current_date, current_date + 364) RETURNING id",
			tenantID, personID, s.typeID).Scan(&s.membershipID); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO membership_terms (tenant_id, membership_id, starts_on, ends_on, paid_by) VALUES ($1, $2, current_date, current_date + 364, 'cash') RETURNING id",
			tenantID, s.membershipID).Scan(&s.termID); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO membership_cancellations (tenant_id, membership_id) VALUES ($1, $2) RETURNING id",
			tenantID, s.membershipID).Scan(&s.cancellationID); err != nil {
			t.Fatal(err)
		}
		return s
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
		q := membershipsdb.New(tx)
		today := time.Now().UTC().Truncate(24 * time.Hour)
		if _, err := q.GetType(ctx, b.typeID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's type: err = %v", err)
		}
		if _, err := q.GetMembershipForUpdate(ctx, b.membershipID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's membership: err = %v", err)
		}
		if ok, err := q.MembershipExists(ctx, b.membershipID); err != nil || ok {
			t.Errorf("tenant A finds tenant B's membership: %v (%v)", ok, err)
		}
		if _, err := q.GetAnyMembership(ctx, b.membershipID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's membership, deleted or not: err = %v", err)
		}
		if got, err := q.ListTimelineMemberships(ctx, membershipsdb.ListTimelineMembershipsParams{PersonID: f.b.person.ID, PageSize: 10}); err != nil || len(got) != 0 {
			t.Errorf("tenant A reading tenant B's member's timeline: %v (%v)", got, err)
		}
		if _, err := q.TimelineMembershipAt(ctx, membershipsdb.TimelineMembershipAtParams{ID: b.cancellationID, PersonID: f.b.person.ID}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's cancellation: err = %v", err)
		}
		if got, err := q.ListTimelineMemberships(ctx, membershipsdb.ListTimelineMembershipsParams{PersonID: f.a.person.ID, PageSize: 10}); err != nil || len(got) != 2 {
			t.Errorf("tenant A's own timeline = %v (%v), want its term and cancellation", got, err)
		}
		if err := q.MoveCancellations(ctx, membershipsdb.MoveCancellationsParams{ToMembership: a.membershipID, FromMembership: b.membershipID}); err != nil {
			return err
		}
		if got, err := q.ExportedMemberships(ctx, []uuid.UUID{f.b.person.ID}); err != nil || len(got) != 0 {
			t.Errorf("tenant A exporting tenant B's memberships: %v (%v)", got, err)
		}
		if used, err := q.TypeHasMemberships(ctx, b.typeID); err != nil || used {
			t.Errorf("tenant A sees tenant B's type in use: %v (%v)", used, err)
		}
		types, err := q.ListTypes(ctx, membershipsdb.ListTypesParams{Today: today})
		if err != nil {
			return err
		}
		if len(types) != 1 || types[0].ID != a.typeID {
			t.Errorf("tenant A's types = %v, want only its own", types)
		}
		rows, err := q.ListMemberships(ctx, membershipsdb.ListMembershipsParams{Today: today, PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].ID != a.membershipID {
			t.Errorf("tenant A's memberships = %v, want only its own", rows)
		}
		if terms, err := q.ListTerms(ctx, b.membershipID); err != nil || len(terms) != 0 {
			t.Errorf("tenant A reading tenant B's terms: %v (%v)", terms, err)
		}
		ending, err := q.EndingOn(ctx, []time.Time{today.AddDate(0, 0, 364)})
		if err != nil || len(ending) != 1 || ending[0].ID != a.membershipID {
			t.Errorf("tenant A's endings = %v (%v)", ending, err)
		}
		if _, err := q.DeleteMembership(ctx, b.membershipID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A deleting tenant B's membership: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var still uuid.UUID
	if err := db.Superuser.QueryRow(ctx, "SELECT membership_id FROM membership_cancellations WHERE id = $1", b.cancellationID).Scan(&still); err != nil || still != b.membershipID {
		t.Errorf("tenant A moved tenant B's cancellation to %v (%v)", still, err)
	}
	requireSQLState(t, inA(t, "INSERT INTO membership_types (tenant_id, name_en) VALUES ($1, 'x')", f.b.tenant.ID), insufficientPrivilege)
	// A tenant's membership names only its own people and types.
	requireSQLState(t, inA(t, "INSERT INTO person_memberships (tenant_id, person_id, type_id) VALUES ($1, $2, $3)",
		f.a.tenant.ID, f.b.person.ID, a.typeID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO person_memberships (tenant_id, person_id, type_id) VALUES ($1, $2, $3)",
		f.a.tenant.ID, f.a.person.ID, b.typeID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO membership_terms (tenant_id, membership_id, starts_on, paid_by) VALUES ($1, $2, current_date, 'cash')",
		f.a.tenant.ID, b.membershipID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO membership_cancellations (tenant_id, membership_id) VALUES ($1, $2)",
		f.a.tenant.ID, b.membershipID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO membership_cancellations (tenant_id, membership_id) VALUES ($1, $2)",
		f.b.tenant.ID, b.membershipID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE membership_cancellations SET cancelled_at = now()"), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE person_memberships SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE membership_terms SET note = 'x'"), insufficientPrivilege)
	for _, table := range []string{"membership_types", "person_memberships", "membership_terms", "membership_cancellations"} {
		requireSQLState(t, inA(t, "DELETE FROM "+table), insufficientPrivilege)
	}

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE membership_types SET name_en = NULL, name_fr = NULL",
		"UPDATE membership_types SET term_months = 5",
		"UPDATE membership_types SET price_cents = 50",
		"UPDATE person_memberships SET ends_on = joined_on - 1",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	requireSQLState(t, inA(t, "INSERT INTO membership_terms (tenant_id, membership_id, starts_on, paid_by) VALUES ($1, $2, current_date, 'payment')",
		f.a.tenant.ID, a.membershipID), "23514")
	// One live membership per person and type.
	requireSQLState(t, inA(t, "INSERT INTO person_memberships (tenant_id, person_id, type_id) VALUES ($1, $2, $3)",
		f.a.tenant.ID, f.a.person.ID, a.typeID), "23505")
}
