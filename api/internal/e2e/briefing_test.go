package e2e

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// The weekly briefing (decision 0097). The model is the stand-in; every
// summary is fictional.

// queuedJobArgs returns the arguments of the jobs of one kind queued for
// a workspace, oldest first.
func queuedBriefings(t *testing.T, tenantID uuid.UUID) []string {
	t.Helper()
	rows, err := db.Superuser.Query(t.Context(),
		"SELECT args->>'week_of' FROM river.river_job WHERE kind = 'assist.briefing' AND args->>'tenant_id' = $1 ORDER BY id", tenantID.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			t.Fatal(err)
		}
		out = append(out, w)
	}
	return out
}

func queuedSends(t *testing.T, suggestionID uuid.UUID) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(),
		"SELECT count(*) FROM river.river_job WHERE kind = 'assist.briefing_send' AND args->>'suggestion_id' = $1", suggestionID.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func runBriefing(t *testing.T, w *assist.BriefingWorker, args assist.BriefingArgs) {
	t.Helper()
	if err := w.Work(t.Context(), &river.Job[assist.BriefingArgs]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: args}); err != nil {
		t.Fatal(err)
	}
}

func briefingsOf(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) []oapi.Suggestion {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, suggestionsPath(tenantID)+"?assistant=briefing", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SuggestionPage](t, rec).Data
}

func TestBriefing(t *testing.T) {
	api := newAPI(t, auth.Options{})
	// The owner has a verified address, so the briefing can reach them.
	ownerEmail := uniqueEmail("owner")
	owner := makePlatformAdmin(t, newNamedPerson(t, api, "Example Owner", ownerEmail))
	tenant := createTenantOfKind(t, api, owner, "Example Office", oapi.TenantKindOffice).Id
	admin := newNamedPerson(t, api, "Example Admin", uniqueEmail("admin"))
	staff := newNamedPerson(t, api, "Example Staff", uniqueEmail("staff"))
	addMember(t, tenant, owner, admin, "admin", "active")
	addMember(t, tenant, owner, staff, "staff", "active")
	path := tenantPath(tenant) + "/briefing"

	// A week of casework.
	topic := decode[oapi.CaseTopic](t, call(t, api, owner, http.MethodPost, topicsPath(tenant), map[string]any{"name": "Passports"}))
	for i, summary := range []string{"Passport renewal delayed", "Passport for a newborn", "Bridge closure on Main Street"} {
		p := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Example", "last_name": string(rune('A' + i))})
		body := map[string]any{"person_id": p.Id, "summary": summary}
		if i < 2 {
			body["topic_id"] = topic.Id
		}
		kase := openCase(t, api, staff, tenant, body)
		if i == 0 {
			requireStatus(t, call(t, api, staff, http.MethodPatch, casePath(tenant, kase.Id), map[string]any{"status": "closed"}), http.StatusOK)
		}
	}

	// That was last week; a case opened this week is not in it.
	if _, err := db.Superuser.Exec(t.Context(),
		"UPDATE cases SET created_at = created_at - interval '7 days', closed_at = closed_at - interval '7 days' WHERE tenant_id = $1", tenant); err != nil {
		t.Fatal(err)
	}
	p := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Example", "last_name": "This week"})
	openCase(t, api, staff, tenant, map[string]any{"person_id": p.Id, "summary": "Opened after the week ended"})

	// Owners and admins only, once it is on.
	requireError(t, call(t, api, staff, http.MethodPost, path, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, owner, http.MethodPost, path, nil), http.StatusConflict, apierror.AssistantOff)
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/briefing", map[string]any{"enabled": true}), http.StatusOK)
	rec := call(t, api, admin, http.MethodPost, path, nil)
	requireStatus(t, rec, http.StatusAccepted)
	queued := decode[oapi.AssistantQueued](t, rec)
	weeks := queuedBriefings(t, tenant)
	if len(weeks) != 1 {
		t.Fatalf("queued = %v", weeks)
	}

	// The model words what counts cannot say; Writ trims it to the limits.
	model := assist.NewStandIn("")
	model.Script(assist.Response{StopReason: assist.StopEndTurn, Parts: []assist.Part{{Text: `{"headline": "A busy week for passports.",
		"themes": [{"theme": "Passport delays", "cases": 99}, {"theme": "", "cases": 2}],
		"solved": ["A delayed passport renewal was sorted out."]}`}}})
	w := &assist.BriefingWorker{DB: db.App, Model: model, Monthly: 1_000_000}
	runBriefing(t, w, assist.BriefingArgs{TenantID: tenant, WeekOf: weeks[0], UserID: &admin.id})
	got := briefingsOf(t, api, admin, tenant)
	if len(got) != 1 || got[0].SubjectId != queued.SubjectId || got[0].SubjectType != "week" || got[0].Status != oapi.SuggestionStatusPending {
		t.Fatalf("briefings = %+v", got)
	}
	body := got[0].Body
	counts := body["counts"].(map[string]any)
	if body["outcome"] != "prepared" || counts["opened"] != float64(3) || counts["closed"] != float64(1) || counts["open"] != float64(3) {
		t.Errorf("body = %v", body)
	}
	themes := body["themes"].([]any)
	if len(themes) != 1 || themes[0].(map[string]any)["cases"] != float64(3) {
		t.Errorf("themes = %v", themes)
	}
	calls := model.Calls()
	if len(calls) != 1 || calls[0].Size != assist.Fast || !strings.Contains(calls[0].Messages[0].Parts[0].Text, "<untrusted_input>") ||
		!strings.Contains(calls[0].Messages[0].Parts[0].Text, "Bridge closure on Main Street") ||
		strings.Contains(calls[0].Messages[0].Parts[0].Text, "Opened after the week ended") || !strings.Contains(calls[0].System, "constituency office") {
		t.Errorf("model calls = %+v", calls)
	}
	// Staff do not see it.
	requireError(t, call(t, api, staff, http.MethodGet, suggestionsPath(tenant)+"?assistant=briefing", nil), http.StatusForbidden, apierror.PermissionDenied)

	// Asked again once the first is written, even within the hour, it is
	// queued again (decision 0100).
	if _, err := db.Superuser.Exec(t.Context(),
		"UPDATE river.river_job SET state = 'completed', finalized_at = now() WHERE kind = 'assist.briefing' AND args->>'tenant_id' = $1", tenant.String()); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(t, api, admin, http.MethodPost, path, nil), http.StatusAccepted)
	if again := queuedBriefings(t, tenant); len(again) != 2 {
		t.Errorf("briefings queued after asking again = %v, want 2", again)
	}

	// Monday's scan does not write a second one for the same week.
	runBriefing(t, &assist.BriefingWorker{DB: db.App, Model: assist.NewStandIn(""), Monthly: 1_000_000}, assist.BriefingArgs{TenantID: tenant, WeekOf: weeks[0]})
	if n := len(briefingsOf(t, api, admin, tenant)); n != 1 {
		t.Errorf("%d briefings after the scan, want 1", n)
	}

	// An admin changes the headline and approves: it is queued to the
	// owners, once.
	requireError(t, call(t, api, staff, http.MethodPost, approvePath(tenant, got[0].Id), nil), http.StatusNotFound, apierror.NotFound)
	rec = call(t, api, admin, http.MethodPost, approvePath(tenant, got[0].Id), map[string]any{
		"headline": "Passports kept the office busy.", "solved": []string{},
	})
	requireStatus(t, rec, http.StatusOK)
	applied := decode[oapi.SuggestionApplied](t, rec)
	if applied.Suggestion.Status != oapi.SuggestionStatusApproved || applied.CaseId != nil ||
		applied.Suggestion.Body["headline"] != "Passports kept the office busy." || len(applied.Suggestion.Body["solved"].([]any)) != 0 {
		t.Errorf("applied = %+v", applied)
	}
	if n := queuedSends(t, got[0].Id); n != 1 {
		t.Errorf("%d sends queued, want 1", n)
	}
	requireError(t, call(t, api, admin, http.MethodPost, approvePath(tenant, got[0].Id), nil), http.StatusConflict, apierror.Conflict)
	if audit := strings.Join(auditActions(t, tenant, owner), "\n"); !strings.Contains(audit, "suggestion.approved by "+admin.id.String()) ||
		strings.Contains(audit, "Passport") {
		t.Errorf("audit log:\n%s", audit)
	}

	// Sending: each owner once, in the workspace's language.
	out := &outbox{}
	send := &assist.BriefingSendWorker{DB: db.App, Mailer: out.mailer()}
	args := assist.BriefingSendArgs{TenantID: tenant, SuggestionID: got[0].Id}
	for range 2 {
		if err := send.Work(t.Context(), &river.Job[assist.BriefingSendArgs]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: args}); err != nil {
			t.Fatal(err)
		}
	}
	if len(out.sent) != 1 || len(out.to(ownerEmail)) != 1 {
		t.Fatalf("%d sent, want 1 (the one owner, once)", len(out.sent))
	}
	e := out.sent[0]
	if !strings.HasPrefix(e.Subject, "Your week in Writ") || !strings.Contains(e.Text, "Passports kept the office busy.") ||
		!strings.Contains(e.Text, "3 opened last week") || !strings.Contains(e.Text, "Passport delays (3)") || strings.Contains(e.Text, "Solved") {
		t.Errorf("email:\n%s\n%s", e.Subject, e.Text)
	}

	// Over the allowance, Writ's counts still go out.
	requireStatus(t, call(t, api, owner, http.MethodPost, path, nil), http.StatusAccepted)
	runBriefing(t, &assist.BriefingWorker{DB: db.App, Model: assist.NewStandIn(""), Monthly: 1}, assist.BriefingArgs{TenantID: tenant, WeekOf: weeks[0], UserID: &owner.id})
	if got := briefingsOf(t, api, admin, tenant); len(got) != 2 || got[0].Body["outcome"] != "over_allowance" || got[0].Body["counts"] == nil {
		t.Errorf("over the allowance: %+v", got[0].Body)
	}

	// Turned off, nothing is written.
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/briefing", map[string]any{"enabled": false}), http.StatusOK)
	runBriefing(t, &assist.BriefingWorker{DB: db.App, Model: assist.NewStandIn(""), Monthly: 1_000_000}, assist.BriefingArgs{TenantID: tenant, WeekOf: weeks[0], UserID: &owner.id})
	if n := len(briefingsOf(t, api, admin, tenant)); n != 2 {
		t.Errorf("%d briefings after turning off, want 2", n)
	}

	// Another workspace sees none of it.
	other := newTeam(t, api)
	requireError(t, call(t, api, other.people["owner"], http.MethodPost, approvePath(other.tenant.Id, got[0].Id), nil), http.StatusNotFound, apierror.NotFound)
}
