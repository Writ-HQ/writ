package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/database"
)

func TestTenantCannotReadOrWriteAnotherTenantsAssistData(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	seed := func(tenantID uuid.UUID) (suggestion uuid.UUID) {
		t.Helper()
		if _, err := db.Superuser.Exec(ctx,
			"INSERT INTO assist_settings (tenant_id, assistant, enabled) VALUES ($1, 'intake', true)", tenantID); err != nil {
			t.Fatal(err)
		}
		if err := db.Superuser.QueryRow(ctx,
			`INSERT INTO assist_suggestions (tenant_id, assistant, subject_type, subject_id, body, expires_at)
			 VALUES ($1, 'intake', 'case', gen_random_uuid(), '{"reply":"Hello"}', now() + interval '1 day') RETURNING id`,
			tenantID).Scan(&suggestion); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Superuser.Exec(ctx,
			"INSERT INTO assist_usage (tenant_id, day, size, calls, input_tokens, output_tokens) VALUES ($1, current_date, 'fast', 1, 100, 10)",
			tenantID); err != nil {
			t.Fatal(err)
		}
		return suggestion
	}
	a := seed(f.a.tenant.ID)
	b := seed(f.b.tenant.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := assistdb.New(tx)
		if _, err := q.GetSuggestion(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's suggestion: err = %v", err)
		}
		rows, err := q.ListSuggestions(ctx, assistdb.ListSuggestionsParams{Assistants: []string{"intake"}, PageSize: 10})
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].ID != a {
			t.Errorf("tenant A's suggestions = %v, want only its own", rows)
		}
		if _, err := q.DecideSuggestion(ctx, assistdb.DecideSuggestionParams{Status: "dismissed", ID: b}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A deciding tenant B's suggestion: err = %v", err)
		}
		settings, err := q.ListSettings(ctx)
		if err != nil {
			return err
		}
		if len(settings) != 1 {
			t.Errorf("tenant A sees %d settings, want its own 1", len(settings))
		}
		// Only tenant A's tokens count towards its allowance.
		if n, err := q.TokensSince(ctx, time.Now().AddDate(0, 0, -1)); err != nil || n != 110 {
			t.Errorf("tenant A's tokens = %d (%v), want 110", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"INSERT INTO assist_settings (tenant_id, assistant, enabled) VALUES ($1, 'briefing', true)",
		`INSERT INTO assist_suggestions (tenant_id, assistant, subject_type, subject_id, body, expires_at)
		 VALUES ($1, 'intake', 'case', gen_random_uuid(), '{}', now())`,
		"INSERT INTO assist_usage (tenant_id, day, size) VALUES ($1, current_date - 1, 'fast')",
		"UPDATE assist_suggestions SET tenant_id = $1",
	} {
		requireSQLState(t, inA(t, sql, f.b.tenant.ID), insufficientPrivilege)
	}
	// Only the purge tool deletes.
	for _, table := range []string{"assist_settings", "assist_suggestions", "assist_usage"} {
		requireSQLState(t, inA(t, "DELETE FROM "+table), insufficientPrivilege)
	}
	// A suggestion names only its own tenant's people.
	var personB uuid.UUID
	if err := db.Superuser.QueryRow(ctx, "INSERT INTO people (tenant_id, first_name) VALUES ($1, 'Alex') RETURNING id", f.b.tenant.ID).Scan(&personB); err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "UPDATE assist_suggestions SET person_id = $1", personB), "23503")

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE assist_suggestions SET body = '[]'",
		"UPDATE assist_suggestions SET status = 'done'",
		"UPDATE assist_suggestions SET status = 'dismissed'",
		"UPDATE assist_suggestions SET decided_at = now()",
		"UPDATE assist_suggestions SET decided_by = '" + f.a.user.ID.String() + "'",
		"UPDATE assist_suggestions SET assistant = 'Intake'",
		"UPDATE assist_suggestions SET body = jsonb_build_object('x', repeat('a', 70000))",
		"UPDATE assist_usage SET size = 'huge'",
		"UPDATE assist_usage SET input_tokens = -1",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	if err := inA(t, "UPDATE assist_suggestions SET status = 'dismissed', decided_at = now(), decided_by = $1", f.a.user.ID); err != nil {
		t.Errorf("dismissing a suggestion: %v", err)
	}
}

// A workspace over its monthly allowance gets no more calls; each call's
// tokens are counted under the workspace, by day and size.
func TestMeteredKeepsToTheMonthlyAllowance(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	model := assist.NewStandIn("")
	model.Script(
		assist.Response{StopReason: assist.StopEndTurn, Usage: assist.Usage{InputTokens: 600, OutputTokens: 100}},
		assist.Response{StopReason: assist.StopEndTurn, Usage: assist.Usage{InputTokens: 300, OutputTokens: 50}},
	)
	now := func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	// Last month's tokens do not count.
	if _, err := db.Superuser.Exec(ctx, "INSERT INTO assist_usage (tenant_id, day, size, calls, input_tokens) VALUES ($1, '2026-11-30', 'fast', 1, 5000)", f.a.tenant.ID); err != nil {
		t.Fatal(err)
	}
	m := assist.Metered{Model: model, DB: db.App, TenantID: f.a.tenant.ID, Monthly: 1000, Now: now}
	req := assist.Request{Size: assist.Fast}
	for i := range 2 {
		if _, err := m.Respond(ctx, req); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	if _, err := m.Respond(ctx, req); !errors.Is(err, assist.ErrOverBudget) {
		t.Errorf("over the allowance: err = %v", err)
	}
	if n := len(model.Calls()); n != 2 {
		t.Errorf("the model was called %d times, want 2", n)
	}
	var calls, in, out int64
	if err := db.Superuser.QueryRow(ctx, "SELECT calls, input_tokens, output_tokens FROM assist_usage WHERE tenant_id = $1 AND day = '2026-12-15' AND size = 'fast'",
		f.a.tenant.ID).Scan(&calls, &in, &out); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || in != 900 || out != 150 {
		t.Errorf("usage = %d calls, %d in, %d out", calls, in, out)
	}
	// Another workspace has its own allowance.
	other := assist.Metered{Model: assist.NewStandIn(""), DB: db.App, TenantID: f.b.tenant.ID, Monthly: 1000, Now: now}
	if _, err := other.Respond(ctx, req); err != nil {
		t.Errorf("another workspace: %v", err)
	}
}

// The Monday scan sees, across workspaces, only which live workspaces have
// an assistant on and their time zone; afterwards the transaction sees no
// one's settings.
func TestAssistantsOnSaysOnlyWhichAreOn(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	for tenant, on := range map[uuid.UUID]bool{f.a.tenant.ID: true, f.b.tenant.ID: false} {
		if _, err := db.Superuser.Exec(ctx,
			"INSERT INTO assist_settings (tenant_id, assistant, enabled) VALUES ($1, 'briefing', $2)", tenant, on); err != nil {
			t.Fatal(err)
		}
	}
	err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := assistdb.New(tx)
		rows, err := q.AssistantsOn(ctx, "briefing")
		if err != nil {
			return err
		}
		var found []uuid.UUID
		for _, r := range rows {
			found = append(found, r.TenantID)
			if r.TenantID == f.a.tenant.ID && r.TimeZone == "" {
				t.Error("no time zone")
			}
		}
		if len(found) != 1 || found[0] != f.a.tenant.ID {
			t.Errorf("on = %v, want only tenant A", found)
		}
		var seen int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM assist_settings").Scan(&seen); err != nil {
			return err
		}
		if seen != 0 {
			t.Errorf("after the scan the transaction sees %d settings", seen)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
