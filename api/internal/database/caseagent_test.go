package database_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/cases"
)

// Agencies and case agents (decision 0098) are each workspace's own.
func TestTenantCannotReadOrWriteAnotherTenantsAgenciesOrCaseAgents(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	seed := func(tenantID, userID uuid.UUID) (agency, caseID uuid.UUID) {
		t.Helper()
		if err := db.Superuser.QueryRow(ctx, "SELECT id FROM cases WHERE tenant_id = $1 LIMIT 1", tenantID).Scan(&caseID); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx,
			"INSERT INTO agencies (tenant_id, name, email, response_days) VALUES ($1, 'Passport Program', 'mp@example.ca', 15) RETURNING id",
			tenantID).Scan(&agency); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Superuser.Exec(ctx,
			"INSERT INTO case_agents (tenant_id, case_id, started_by, state, agency_id) VALUES ($1, $2, $3, 'active', $4)",
			tenantID, caseID, userID, agency); err != nil {
			t.Fatal(err)
		}
		return agency, caseID
	}
	agencyA, caseA := seed(f.a.tenant.ID, f.a.user.ID)
	agencyB, caseB := seed(f.b.tenant.ID, f.b.user.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		list, err := cases.AgenciesTx(ctx, tx)
		if err != nil {
			return err
		}
		if len(list) != 1 || list[0].ID != agencyA {
			t.Errorf("tenant A's agencies = %v, want only its own", list)
		}
		if _, err := cases.AgencyTx(ctx, tx, agencyB); !errors.Is(err, cases.ErrNotFound) {
			t.Errorf("tenant A reading tenant B's agency: err = %v", err)
		}
		q := assistdb.New(tx)
		if _, err := q.GetCaseAgent(ctx, caseB); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's case agent: err = %v", err)
		}
		if _, err := q.SetCaseAgentState(ctx, assistdb.SetCaseAgentStateParams{CaseID: caseB, State: "stopped"}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A stopping tenant B's case agent: err = %v", err)
		}
		if got, err := q.GetCaseAgent(ctx, caseA); err != nil || got.AgencyID.UUID != agencyA {
			t.Errorf("tenant A's own case agent = %+v (%v)", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"INSERT INTO agencies (tenant_id, name, email, response_days) VALUES ($1, 'Other', 'x@example.ca', 10)",
		"UPDATE agencies SET tenant_id = $1",
		"UPDATE case_agents SET tenant_id = $1",
	} {
		requireSQLState(t, inA(t, sql, f.b.tenant.ID), insufficientPrivilege)
	}
	// A case agent names only its own tenant's cases and agencies.
	requireSQLState(t, inA(t, "INSERT INTO case_agents (tenant_id, case_id, started_by, state) VALUES ($1, $2, $3, 'active')",
		f.a.tenant.ID, caseB, f.a.user.ID), "23503")
	requireSQLState(t, inA(t, "UPDATE case_agents SET agency_id = $1", agencyB), "23503")
	// Only the purge tool deletes.
	for _, table := range []string{"agencies", "case_agents"} {
		requireSQLState(t, inA(t, "DELETE FROM "+table), insufficientPrivilege)
	}
	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE agencies SET response_days = 0",
		"UPDATE agencies SET email = 'not an address'",
		"UPDATE agencies SET name = ' padded '",
		"UPDATE case_agents SET state = 'running'",
		"UPDATE case_agents SET last_outcome = 'great'",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
}
