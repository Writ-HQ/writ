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

func compliancePath(tenantID, mailingID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/mailings/" + mailingID.String() + "/compliance-check"
}

// queuedChecks counts the compliance checks waiting for a mailing.
func queuedComplianceChecks(t *testing.T, mailingID uuid.UUID) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(),
		"SELECT count(*) FROM river.river_job WHERE kind = 'assist.compliance_check' AND args->>'mailing_id' = $1", mailingID.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func runComplianceCheck(t *testing.T, w *assist.ComplianceWorker, tenantID, userID, mailingID uuid.UUID) {
	t.Helper()
	job := &river.Job[assist.ComplianceArgs]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: assist.ComplianceArgs{TenantID: tenantID, UserID: userID, MailingID: mailingID}}
	if err := w.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
}

func complianceChecksOf(t *testing.T, api http.Handler, as person, tenantID, mailingID uuid.UUID) []oapi.Suggestion {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, suggestionsPath(tenantID)+"?assistant=compliance_check&subject_type=mailing&subject_id="+mailingID.String(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SuggestionPage](t, rec).Data
}

func TestComplianceCheck(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api) // an office
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	draft := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Town hall", "require_opt_in": false,
		"en": map[string]any{"subject": "Town hall", "body": "Join us on Monday at 7 p.m. at the library.\n\nVote for our party in the fall!"},
		"fr": map[string]any{"subject": "Assemblée publique", "body": "Joignez-vous à nous mardi à 19 h à la bibliothèque."},
	})

	// Off until an owner or admin turns it on.
	requireError(t, call(t, api, staff, http.MethodPost, compliancePath(tenant, draft.Id), nil), http.StatusConflict, apierror.AssistantOff)
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/compliance_check", map[string]any{"enabled": true}), http.StatusOK)

	// Staff who write mailings ask for it; volunteers cannot.
	requireError(t, call(t, api, volunteer, http.MethodPost, compliancePath(tenant, draft.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, compliancePath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
	rec := call(t, api, staff, http.MethodPost, compliancePath(tenant, draft.Id), nil)
	requireStatus(t, rec, http.StatusAccepted)
	if got := decode[oapi.ComplianceCheckQueued](t, rec); got.MailingId != draft.Id {
		t.Errorf("queued = %+v", got)
	}
	// Asking again while one waits queues nothing more.
	requireStatus(t, call(t, api, staff, http.MethodPost, compliancePath(tenant, draft.Id), nil), http.StatusAccepted)
	if n := queuedComplianceChecks(t, draft.Id); n != 1 {
		t.Errorf("%d checks queued, want 1", n)
	}
	if got := strings.Join(auditActions(t, tenant, owner), "\n"); !strings.Contains(got, "assistant.asked by "+staff.id.String()) {
		t.Errorf("audit log:\n%s", got)
	}

	// The worker reads the draft, the model answers, and the result is a
	// suggestion the team can read.
	model := assist.NewStandIn("")
	model.Script(assist.Response{StopReason: assist.StopEndTurn, Usage: assist.Usage{InputTokens: 900, OutputTokens: 200}, Parts: []assist.Part{{Text: `Here is the check:
{"summary": "Two problems to fix before sending.",
 "findings": [
  {"check": "plain_language", "severity": "warning", "language": "en", "excerpt": "Join us on Monday", "explanation": "Fine, but short."},
  {"check": "language_match", "severity": "note", "language": null, "excerpt": "Joignez-vous à nous mardi", "explanation": "The English says Monday; the French says Tuesday."},
  {"check": "partisan", "severity": "warning", "language": "en", "excerpt": "Vote for our party in the fall!", "explanation": "An office may not ask for votes."},
  {"check": "made_up", "severity": "warning", "language": "en", "excerpt": "", "explanation": "Not a check."},
  {"check": "partisan", "severity": "warning", "language": "en", "excerpt": "Words not in the draft", "explanation": "Quoted wrongly."}
 ]}`}}})
	w := &assist.ComplianceWorker{DB: db.App, Model: model, Monthly: 1_000_000}
	runComplianceCheck(t, w, tenant, staff.id, draft.Id)
	got := complianceChecksOf(t, api, staff, tenant, draft.Id)
	if len(got) != 1 || got[0].Status != oapi.SuggestionStatusPending || got[0].Assistant != oapi.AssistantKindComplianceCheck {
		t.Fatalf("checks = %+v", got)
	}
	body := got[0].Body
	if body["outcome"] != "checked" || body["language"] != "en" || body["summary"] != "Two problems to fix before sending." {
		t.Errorf("body = %v", body)
	}
	var checks []string
	for _, f := range body["findings"].([]any) {
		f := f.(map[string]any)
		checks = append(checks, f["check"].(string)+":"+f["severity"].(string)+":"+f["excerpt"].(string))
	}
	want := []string{
		"opt_in:note:",
		"language_match:warning:Joignez-vous à nous mardi",
		"partisan:warning:Vote for our party in the fall!",
		"partisan:warning:",
		"plain_language:note:Join us on Monday",
	}
	if strings.Join(checks, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(checks, "\n"), strings.Join(want, "\n"))
	}
	// The draft went to the model as untrusted data, once.
	calls := model.Calls()
	if len(calls) != 1 || calls[0].Size != assist.Strong || !strings.Contains(calls[0].Messages[0].Parts[0].Text, "<untrusted_input>") ||
		!strings.Contains(calls[0].Messages[0].Parts[0].Text, "a constituency office") {
		t.Errorf("model calls = %+v", calls)
	}
	// The suggestion holds no excerpt the model made up, and the audit
	// log holds no words of the draft.
	if strings.Contains(strings.Join(auditActions(t, tenant, owner), "\n"), "Monday") {
		t.Error("the audit log holds the draft's words")
	}

	// Over the allowance, Writ's own rules still run.
	poor := &assist.ComplianceWorker{DB: db.App, Model: assist.NewStandIn(""), Monthly: 1}
	runComplianceCheck(t, poor, tenant, staff.id, draft.Id)
	got = complianceChecksOf(t, api, staff, tenant, draft.Id)
	if len(got) != 2 || got[0].Body["outcome"] != "over_allowance" || len(got[0].Body["findings"].([]any)) != 1 {
		t.Errorf("over the allowance: %+v", got)
	}
	// An answer that cannot be read is a failed check, not a failed job.
	garbled := assist.NewStandIn("")
	garbled.Script(assist.Response{StopReason: assist.StopEndTurn, Parts: []assist.Part{{Text: "Sorry, no."}}})
	runComplianceCheck(t, &assist.ComplianceWorker{DB: db.App, Model: garbled, Monthly: 1_000_000}, tenant, staff.id, draft.Id)
	if got = complianceChecksOf(t, api, staff, tenant, draft.Id); got[0].Body["outcome"] != "failed" {
		t.Errorf("garbled: %+v", got[0].Body)
	}

	// Turned off, a queued check does nothing.
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/compliance_check", map[string]any{"enabled": false}), http.StatusOK)
	runComplianceCheck(t, &assist.ComplianceWorker{DB: db.App, Model: assist.NewStandIn(""), Monthly: 1_000_000}, tenant, staff.id, draft.Id)
	if n := len(complianceChecksOf(t, api, staff, tenant, draft.Id)); n != 3 {
		t.Errorf("%d checks after turning off, want 3", n)
	}

	// Another workspace cannot ask about this mailing.
	other := newTeam(t, api)
	requireStatus(t, call(t, api, other.people["owner"], http.MethodPut, assistantsPath(other.tenant.Id)+"/compliance_check", map[string]any{"enabled": true}), http.StatusOK)
	requireError(t, call(t, api, other.people["staff"], http.MethodPost, compliancePath(other.tenant.Id, draft.Id), nil), http.StatusNotFound, apierror.NotFound)
}
