package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The intake assistant (decision 0096). The model is the stand-in, given
// each step's answer; every name and address is fictional.

func intakePath(tenantID, emailID uuid.UUID) string {
	return tenantPath(tenantID) + "/case-emails/" + emailID.String() + "/intake"
}

func queuedIntakes(t *testing.T, emailID uuid.UUID) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(),
		"SELECT count(*) FROM river.river_job WHERE kind = 'assist.intake' AND args->>'email_id' = $1", emailID.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func intakeWorker(model assist.Model) *assist.IntakeWorker {
	return &assist.IntakeWorker{DB: db.App, Model: model, Monthly: 1_000_000, Services: assist.IntakeServices{
		Tenants: tenants.NewService(db.App, tenants.Options{}), People: contacts.NewService(db.App, testErasureKey),
		Cases: cases.NewService(db.App),
	}}
}

func runIntake(t *testing.T, w *assist.IntakeWorker, tenantID, userID, emailID uuid.UUID) {
	t.Helper()
	job := &river.Job[assist.IntakeArgs]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: assist.IntakeArgs{TenantID: tenantID, UserID: userID, EmailID: emailID}}
	if err := w.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
}

func intakesOf(t *testing.T, api http.Handler, as person, tenantID, emailID uuid.UUID) []oapi.Suggestion {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, suggestionsPath(tenantID)+"?assistant=intake&subject_type=case_email&subject_id="+emailID.String(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SuggestionPage](t, rec).Data
}

// useTool is the model asking for one tool.
func useTool(name string, input any) assist.Response {
	b, _ := json.Marshal(input)
	return assist.Response{StopReason: assist.StopToolUse, Usage: assist.Usage{InputTokens: 500, OutputTokens: 50},
		Parts: []assist.Part{{ToolUse: &assist.ToolUse{ID: uuid.NewString(), Name: name, Input: b}}}}
}

var doneTalking = assist.Response{StopReason: assist.StopEndTurn, Parts: []assist.Part{{Text: "Done."}}}

func approvePath(tenantID, suggestionID uuid.UUID) string {
	return suggestionsPath(tenantID) + "/" + suggestionID.String() + "/approve"
}

func waitingEmail(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, subject string) oapi.CaseEmail {
	t.Helper()
	for _, e := range listEmails(t, api, as, tenantID, "?filed=false") {
		if e.Subject == subject {
			return e
		}
	}
	t.Fatalf("no waiting email %q", subject)
	return oapi.CaseEmail{}
}

func TestIntake(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "language": "en",
		"emails": []string{"alex@example.test"}})
	kase := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Hydro bill is wrong"})
	topic := decode[oapi.CaseTopic](t, call(t, api, owner, http.MethodPost, topicsPath(tenant), map[string]any{"name": "Passports"}))
	address := decode[oapi.CaseMailbox](t, call(t, api, staff, http.MethodGet, tenantPath(tenant)+"/case-mailbox", nil)).Address
	r := newReceiver()
	r.OnUnfiled = assist.QueueIntake(inserter(t))

	// Off: an email waits to be filed, and nothing is queued.
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: before"), passed)
	before := waitingEmail(t, api, staff, tenant, "Fwd: before")
	if n := queuedIntakes(t, before.Id); n != 0 {
		t.Errorf("%d queued while off", n)
	}
	requireError(t, call(t, api, staff, http.MethodPost, intakePath(tenant, before.Id), nil), http.StatusConflict, apierror.AssistantOff)

	// On: each new email waiting to be filed queues it, once.
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/intake", map[string]any{"enabled": true}), http.StatusOK)
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: hydro again"), passed)
	email := waitingEmail(t, api, staff, tenant, "Fwd: hydro again")
	if n := queuedIntakes(t, email.Id); n != 1 {
		t.Errorf("%d queued, want 1", n)
	}
	// Asked by hand: staff who work cases, not volunteers.
	requireError(t, call(t, api, volunteer, http.MethodPost, intakePath(tenant, before.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, intakePath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
	rec := call(t, api, staff, http.MethodPost, intakePath(tenant, before.Id), nil)
	requireStatus(t, rec, http.StatusAccepted)
	if got := decode[oapi.AssistantQueued](t, rec); got.SubjectId != before.Id {
		t.Errorf("queued = %+v", got)
	}

	// An existing person and their open case. The model first names a
	// case that is not theirs and is told to fix it.
	model := assist.NewStandIn("")
	model.Script(
		useTool("find_people", map[string]any{"query": "alex@example.test"}),
		useTool("person_cases", map[string]any{"person_id": alex.Id}),
		useTool("propose", map[string]any{"casework": true, "person_id": alex.Id, "case_number": 999,
			"reply": map[string]any{"language": "en", "text": "Thank you, we are looking into it."}}),
		useTool("propose", map[string]any{"casework": true, "person_id": alex.Id, "case_number": kase.Number,
			"reply": map[string]any{"language": "en", "text": "Thank you, we are looking into it."}}),
		doneTalking,
	)
	runIntake(t, intakeWorker(model), tenant, staff.id, email.Id)
	got := intakesOf(t, api, staff, tenant, email.Id)
	if len(got) != 1 || got[0].Status != oapi.SuggestionStatusPending || got[0].PersonId == nil || *got[0].PersonId != alex.Id {
		t.Fatalf("suggestions = %+v", got)
	}
	body := got[0].Body
	if body["outcome"] != "proposed" || body["casework"] != true || body["case"].(map[string]any)["number"] != float64(kase.Number) ||
		body["reply"].(map[string]any)["text"] != "Thank you, we are looking into it." {
		t.Errorf("body = %v", body)
	}
	// The email went to the model as untrusted data; the third call saw
	// the refusal of case 999.
	calls := model.Calls()
	if len(calls) != 5 || calls[0].Size != assist.Strong || !strings.Contains(calls[0].Messages[0].Parts[0].Text, "<untrusted_input>") {
		t.Fatalf("model calls = %d", len(calls))
	}
	last := calls[3].Messages[len(calls[3].Messages)-1].Parts[0].ToolResult
	if last == nil || !last.IsError || !strings.Contains(last.Content, "person_cases returned") {
		t.Errorf("the wrong case number was not refused: %+v", last)
	}

	// Volunteers do not see it; staff approve it: the email is filed on
	// the case.
	requireError(t, call(t, api, volunteer, http.MethodPost, approvePath(tenant, got[0].Id), nil), http.StatusNotFound, apierror.NotFound)
	rec = call(t, api, staff, http.MethodPost, approvePath(tenant, got[0].Id), nil)
	requireStatus(t, rec, http.StatusOK)
	applied := decode[oapi.SuggestionApplied](t, rec)
	if applied.CaseId == nil || *applied.CaseId != kase.Id || *applied.PersonId != alex.Id || applied.Suggestion.Status != oapi.SuggestionStatusApproved {
		t.Errorf("applied = %+v", applied)
	}
	if on := listEmails(t, api, staff, tenant, "?case_id="+kase.Id.String()); len(on) != 1 || on[0].Id != email.Id {
		t.Errorf("on the case = %+v", on)
	}
	requireError(t, call(t, api, staff, http.MethodPost, approvePath(tenant, got[0].Id), nil), http.StatusConflict, apierror.Conflict)
	if audit := strings.Join(auditActions(t, tenant, owner), "\n"); !strings.Contains(audit, "suggestion.approved by "+staff.id.String()) ||
		!strings.Contains(audit, "assistant.asked by "+staff.id.String()) || strings.Contains(audit, "hydro") {
		t.Errorf("audit log:\n%s", audit)
	}

	// Someone new: a new person and a new case, the summary changed on
	// approving.
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: passport"), passed)
	second := waitingEmail(t, api, staff, tenant, "Fwd: passport")
	model = assist.NewStandIn("")
	model.Script(
		useTool("find_people", map[string]any{"query": "sam@example.test"}),
		useTool("case_topics", map[string]any{}),
		useTool("propose", map[string]any{"casework": true,
			"new_person": map[string]any{"first_name": "Sam", "last_name": "Sample", "email": "sam@example.test", "phone": "", "language": "fr"},
			"new_case":   map[string]any{"summary": "Passport renewal stuck", "topic_id": topic.Id, "agency": "Passport Program", "due_on": ""},
			"reply":      map[string]any{"language": "fr", "text": "Merci, nous nous en occupons."}}),
		doneTalking,
	)
	runIntake(t, intakeWorker(model), tenant, staff.id, second.Id)
	got = intakesOf(t, api, staff, tenant, second.Id)
	if len(got) != 1 || got[0].PersonId != nil || got[0].Body["person"].(map[string]any)["new"] == nil {
		t.Fatalf("suggestions = %+v", got)
	}
	rec = call(t, api, staff, http.MethodPost, approvePath(tenant, got[0].Id), map[string]any{"summary": "Passport renewal delayed"})
	requireStatus(t, rec, http.StatusOK)
	applied = decode[oapi.SuggestionApplied](t, rec)
	if applied.CaseId == nil || applied.PersonId == nil {
		t.Fatalf("applied = %+v", applied)
	}
	opened := decode[oapi.Case](t, call(t, api, staff, http.MethodGet, casePath(tenant, *applied.CaseId), nil))
	if opened.Summary != "Passport renewal delayed" || opened.Topic == nil || opened.Topic.Id != topic.Id || opened.Person.Id != *applied.PersonId ||
		opened.Agency == nil || *opened.Agency != "Passport Program" {
		t.Errorf("opened = %+v", opened)
	}
	sam := decode[oapi.Person](t, call(t, api, staff, http.MethodGet, peoplePath(tenant)+"/"+applied.PersonId.String(), nil))
	if sam.FirstName != "Sam" || len(sam.Emails) != 1 || sam.Language != oapi.PersonLanguageFr {
		t.Errorf("sam = %+v", sam)
	}

	// A step refused: what was made stays, and the suggestion waits again.
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: another passport"), passed)
	third := waitingEmail(t, api, staff, tenant, "Fwd: another passport")
	model = assist.NewStandIn("")
	model.Script(
		useTool("case_topics", map[string]any{}),
		useTool("propose", map[string]any{"casework": true,
			"new_person": map[string]any{"first_name": "Robin", "last_name": "Sample", "email": "", "phone": "", "language": ""},
			"new_case":   map[string]any{"summary": "Passport question", "topic_id": topic.Id, "agency": "", "due_on": ""},
			"reply":      map[string]any{"language": "en", "text": "Thank you."}}),
		doneTalking,
	)
	runIntake(t, intakeWorker(model), tenant, staff.id, third.Id)
	pending := intakesOf(t, api, staff, tenant, third.Id)[0]
	requireStatus(t, call(t, api, owner, http.MethodDelete, topicsPath(tenant)+"/"+topic.Id.String(), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodPost, approvePath(tenant, pending.Id), nil), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	after := intakesOf(t, api, staff, tenant, third.Id)[0]
	if after.Status != oapi.SuggestionStatusPending || after.PersonId == nil || after.Body["person"].(map[string]any)["id"] == nil {
		t.Errorf("after a refused step: %+v", after)
	}

	// Not casework: nothing to approve.
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: thanks"), passed)
	fourth := waitingEmail(t, api, staff, tenant, "Fwd: thanks")
	model = assist.NewStandIn("")
	model.Script(useTool("propose", map[string]any{"casework": false, "reason": "A thank-you note."}), doneTalking)
	runIntake(t, intakeWorker(model), tenant, staff.id, fourth.Id)
	thanks := intakesOf(t, api, staff, tenant, fourth.Id)[0]
	if thanks.Body["casework"] != false || thanks.Body["reason"] != "A thank-you note." {
		t.Errorf("thanks = %v", thanks.Body)
	}
	requireError(t, call(t, api, staff, http.MethodPost, approvePath(tenant, thanks.Id), nil), http.StatusConflict, apierror.Conflict)

	// A model that never proposes: a failed reading, not a failed job.
	model = assist.NewStandIn("")
	model.Script(doneTalking)
	runIntake(t, intakeWorker(model), tenant, staff.id, before.Id)
	if got := intakesOf(t, api, staff, tenant, before.Id); len(got) != 1 || got[0].Body["outcome"] != "failed" {
		t.Errorf("never proposed: %+v", got)
	}
	// A filed email is not read again.
	requireError(t, call(t, api, staff, http.MethodPost, intakePath(tenant, email.Id), nil), http.StatusConflict, apierror.Conflict)
	model = assist.NewStandIn("")
	runIntake(t, intakeWorker(model), tenant, staff.id, email.Id)
	if len(model.Calls()) != 0 {
		t.Error("a filed email went to the model")
	}

	// Another workspace sees none of it.
	other := newTeam(t, api)
	requireStatus(t, call(t, api, other.people["owner"], http.MethodPut, assistantsPath(other.tenant.Id)+"/intake", map[string]any{"enabled": true}), http.StatusOK)
	requireError(t, call(t, api, other.people["staff"], http.MethodPost, intakePath(other.tenant.Id, before.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["staff"], http.MethodPost, approvePath(other.tenant.Id, after.Id), nil), http.StatusNotFound, apierror.NotFound)
}
