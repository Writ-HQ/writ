package e2e

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The case agent, part A (decision 0098). The model is the stand-in,
// given each answer; every name and address is fictional.

func agentPath(tenantID, caseID uuid.UUID) string {
	return casePath(tenantID, caseID) + "/agent"
}

func agenciesPath(tenantID uuid.UUID) string {
	return tenantPath(tenantID) + "/agencies"
}

// inserterOf queues jobs for the worker under test; set by the test.
var inserterOf jobs.Inserter

func caseAgentWorker(model assist.Model) *assist.CaseAgentWorker {
	return &assist.CaseAgentWorker{DB: db.App, Inserter: inserterOf, Model: model, Monthly: 1_000_000, Services: assist.CaseAgentServices{
		Tenants: tenants.NewService(db.App, tenants.Options{}), People: contacts.NewService(db.App, testErasureKey),
		Cases: cases.NewService(db.App),
	}}
}

func runCaseAgent(t *testing.T, w *assist.CaseAgentWorker, tenantID, caseID uuid.UUID) {
	t.Helper()
	job := &river.Job[assist.CaseAgentArgs]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: assist.CaseAgentArgs{TenantID: tenantID, CaseID: caseID}}
	if err := w.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
}

func queuedRuns(t *testing.T, caseID uuid.UUID) int {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(),
		"SELECT count(*) FROM river.river_job WHERE kind = 'assist.case_agent' AND args->>'case_id' = $1 AND state IN ('available', 'scheduled')",
		caseID.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func caseSteps(t *testing.T, api http.Handler, as person, tenantID, caseID uuid.UUID) []oapi.Suggestion {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, suggestionsPath(tenantID)+"?assistant=case_agent&subject_type=case&subject_id="+caseID.String(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SuggestionPage](t, rec).Data
}

func TestCaseAgent(t *testing.T) {
	api := newAPI(t, auth.Options{})
	inserterOf = inserter(t)
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "language": "fr",
		"emails": []string{"alex@example.test"}})
	kase := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Passport renewal stuck"})

	// Agencies: owners and admins keep the list, staff read it.
	passport := map[string]any{"name": "Passport Program", "email": "mp-desk@example.test", "response_days": 15}
	requireError(t, call(t, api, staff, http.MethodPost, agenciesPath(tenant), passport), http.StatusForbidden, apierror.PermissionDenied)
	rec := call(t, api, owner, http.MethodPost, agenciesPath(tenant), passport)
	requireStatus(t, rec, http.StatusCreated)
	agency := decode[oapi.Agency](t, rec)
	requireError(t, call(t, api, owner, http.MethodPost, agenciesPath(tenant), map[string]any{"name": "passport program", "email": "x@example.test"}),
		http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, owner, http.MethodPost, agenciesPath(tenant), map[string]any{"name": "Tax", "email": "not an address"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, owner, http.MethodPost, agenciesPath(tenant), map[string]any{"name": "Tax", "email": "tax@example.test", "response_days": 0}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if list := decode[oapi.AgencyList](t, call(t, api, staff, http.MethodGet, agenciesPath(tenant), nil)).Data; len(list) != 1 || list[0].Id != agency.Id || list[0].ResponseDays != 15 {
		t.Errorf("agencies = %+v", list)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, agenciesPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)

	// Off until it is turned on and started on the case.
	got := decode[oapi.CaseAgent](t, call(t, api, staff, http.MethodGet, agentPath(tenant, kase.Id), nil))
	if got.State != oapi.CaseAgentStateOff {
		t.Errorf("agent = %+v", got)
	}
	requireError(t, call(t, api, staff, http.MethodPut, agentPath(tenant, kase.Id), map[string]any{"state": "active"}), http.StatusConflict, apierror.AssistantOff)
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/case_agent", map[string]any{"enabled": true}), http.StatusOK)
	requireError(t, call(t, api, volunteer, http.MethodPut, agentPath(tenant, kase.Id), map[string]any{"state": "active"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPut, agentPath(tenant, uuid.New()), map[string]any{"state": "active"}), http.StatusNotFound, apierror.NotFound)
	rec = call(t, api, staff, http.MethodPut, agentPath(tenant, kase.Id), map[string]any{"state": "active"})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.CaseAgent](t, rec); got.State != oapi.CaseAgentStateActive || got.StartedBy == nil || *got.StartedBy != staff.id {
		t.Errorf("started = %+v", got)
	}
	if n := queuedRuns(t, kase.Id); n != 1 {
		t.Errorf("%d runs queued on starting, want 1", n)
	}

	// An agency email without consent to act is refused, and the model
	// asks the person for it instead: a step that waits for a person.
	model := assist.NewStandIn("")
	model.Script(
		useTool("propose", map[string]any{"step": "agency_enquiry", "reason": "Ask the passport office.", "agency_id": agency.Id,
			"language": "en", "subject": "Constituent file", "text": "Hello."}),
		useTool("propose", map[string]any{"step": "ask_document", "reason": "Consent to act is needed first.", "to": "alex@example.test",
			"language": "fr", "subject": "Votre consentement", "text": "Bonjour, pourriez-vous nous envoyer votre consentement écrit?"}),
	)
	runCaseAgent(t, caseAgentWorker(model), tenant, kase.Id)
	steps := caseSteps(t, api, staff, tenant, kase.Id)
	if len(steps) != 1 || steps[0].Status != oapi.SuggestionStatusPending || steps[0].Body["step"] != "ask_document" ||
		steps[0].PersonId == nil || *steps[0].PersonId != alex.Id {
		t.Fatalf("steps = %+v", steps)
	}
	calls := model.Calls()
	if len(calls) != 2 || calls[0].Size != assist.Strong || !strings.Contains(calls[0].Messages[0].Parts[0].Text, "<untrusted_input>") {
		t.Fatalf("model calls = %d", len(calls))
	}
	if refused := calls[1].Messages[len(calls[1].Messages)-1].Parts[0].ToolResult; refused == nil || !refused.IsError ||
		!strings.Contains(refused.Content, "consent to act") {
		t.Errorf("the agency email was not refused: %+v", refused)
	}
	// While a step waits, the agent does not run again.
	idle := assist.NewStandIn("")
	runCaseAgent(t, caseAgentWorker(idle), tenant, kase.Id)
	if len(idle.Calls()) != 0 {
		t.Errorf("the agent ran with a step waiting")
	}

	// Approving an email step needs the approver's own mailbox; with
	// one, the email is queued from it, the text as changed.
	requireError(t, call(t, api, volunteer, http.MethodPost, approvePath(tenant, steps[0].Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPost, approvePath(tenant, steps[0].Id), nil), http.StatusConflict, apierror.MailboxRequired)
	seedOwnMailbox(t, tenant, staff.id)
	rec = call(t, api, staff, http.MethodPost, approvePath(tenant, steps[0].Id), map[string]any{"subject": "Votre consentement, s'il vous plaît"})
	requireStatus(t, rec, http.StatusOK)
	if applied := decode[oapi.SuggestionApplied](t, rec); applied.Suggestion.Status != oapi.SuggestionStatusApproved ||
		applied.CaseId == nil || *applied.CaseId != kase.Id {
		t.Errorf("applied = %+v", applied)
	}
	var to, subject string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT to_address, subject FROM mailbox_emails WHERE case_id = $1", kase.Id).Scan(&to, &subject); err != nil ||
		to != "alex@example.test" || subject != "Votre consentement, s'il vous plaît" {
		t.Errorf("queued email: %q %q (%v)", to, subject, err)
	}
	requireError(t, call(t, api, staff, http.MethodPost, approvePath(tenant, steps[0].Id), nil), http.StatusConflict, apierror.Conflict)

	// Consent recorded: the agency enquiry goes to the agency's address.
	requireStatus(t, call(t, api, staff, http.MethodPatch, casePath(tenant, kase.Id), map[string]any{"consent_to_act": "written"}), http.StatusOK)
	model = assist.NewStandIn("")
	model.Script(
		useTool("propose", map[string]any{"step": "agency_enquiry", "reason": "Consent is in; ask the passport office.", "agency_id": agency.Id,
			"language": "en", "subject": "Constituent passport file", "text": "Hello, could you tell us where this application stands?"}),
	)
	runCaseAgent(t, caseAgentWorker(model), tenant, kase.Id)
	steps = caseSteps(t, api, staff, tenant, kase.Id)
	if len(steps) != 2 || steps[0].Body["step"] != "agency_enquiry" {
		t.Fatalf("steps = %+v", steps)
	}
	requireStatus(t, call(t, api, staff, http.MethodPost, approvePath(tenant, steps[0].Id), nil), http.StatusOK)
	if err := db.Superuser.QueryRow(t.Context(), "SELECT to_address FROM mailbox_emails WHERE case_id = $1 AND agency_id = $2", kase.Id, agency.Id).Scan(&to); err != nil ||
		to != "mp-desk@example.test" {
		t.Errorf("agency email to %q (%v)", to, err)
	}
	if got := decode[oapi.CaseAgent](t, call(t, api, staff, http.MethodGet, agentPath(tenant, kase.Id), nil)); got.AgencyId == nil || *got.AgencyId != agency.Id {
		t.Errorf("agent after the enquiry = %+v", got)
	}

	// A reminder before the agency's response time is refused; the agent
	// waits instead, until a day it chose.
	model = assist.NewStandIn("")
	until := time.Now().AddDate(0, 0, 16).Format(time.DateOnly)
	model.Script(
		useTool("propose", map[string]any{"step": "agency_reminder", "reason": "Chase them.", "agency_id": agency.Id,
			"language": "en", "subject": "Reminder", "text": "Hello again."}),
		useTool("propose", map[string]any{"step": "wait", "reason": "The passport office has 15 days to answer.", "until": until}),
	)
	runCaseAgent(t, caseAgentWorker(model), tenant, kase.Id)
	got = decode[oapi.CaseAgent](t, call(t, api, staff, http.MethodGet, agentPath(tenant, kase.Id), nil))
	if got.NextCheckAt == nil || got.NextCheckAt.Format(time.DateOnly) != until || got.WaitReason == "" ||
		got.LastOutcome == nil || *got.LastOutcome != oapi.CaseAgentLastOutcomeWaiting {
		t.Errorf("waiting = %+v", got)
	}
	if steps := caseSteps(t, api, staff, tenant, kase.Id); len(steps) != 2 {
		t.Errorf("a wait made a step: %d", len(steps))
	}

	// The agency's reply, recorded: a note and the status, as changed.
	model = assist.NewStandIn("")
	model.Script(
		useTool("propose", map[string]any{"step": "record_reply", "reason": "The office answered.", "note": "Approved, printing this week.", "status": "waiting"}),
	)
	runCaseAgent(t, caseAgentWorker(model), tenant, kase.Id)
	steps = caseSteps(t, api, staff, tenant, kase.Id)
	requireStatus(t, call(t, api, staff, http.MethodPost, approvePath(tenant, steps[0].Id), map[string]any{"note": "Approved; the passport prints this week."}), http.StatusOK)
	if c := decode[oapi.Case](t, call(t, api, staff, http.MethodGet, casePath(tenant, kase.Id), nil)); c.Status != oapi.CaseStatusWaiting {
		t.Errorf("status = %s", c.Status)
	}
	notes := decode[oapi.CaseNoteList](t, call(t, api, staff, http.MethodGet, casePath(tenant, kase.Id)+"/notes", nil)).Data
	if len(notes) != 1 || notes[0].Body != "Approved; the passport prints this week." {
		t.Errorf("notes = %+v", notes)
	}
	// Approving queued the next look (and the note did too: one run).
	if n := queuedRuns(t, kase.Id); n < 1 {
		t.Errorf("no run queued after approving")
	}

	// Two emails in the last seven days were approved; a third is the
	// limit, the fourth is refused.
	for i, want := range []int{http.StatusOK, http.StatusUnprocessableEntity} {
		model = assist.NewStandIn("")
		model.Script(
			useTool("propose", map[string]any{"step": "update_person", "reason": "Tell them.", "language": "fr",
				"subject": "Mise à jour " + string(rune('A'+i)), "text": "Bonne nouvelle."}),
		)
		runCaseAgent(t, caseAgentWorker(model), tenant, kase.Id)
		steps = caseSteps(t, api, staff, tenant, kase.Id)
		requireStatus(t, call(t, api, staff, http.MethodPost, approvePath(tenant, steps[0].Id), nil), want)
	}
	if steps[0].Status != oapi.SuggestionStatusPending {
		t.Errorf("the refused step = %s", steps[0].Status)
	}
	requireStatus(t, call(t, api, staff, http.MethodPost, suggestionsPath(tenant)+"/"+steps[0].Id.String()+"/dismiss", nil), http.StatusOK)

	// Five steps today: the agent does not run again until tomorrow.
	idle = assist.NewStandIn("")
	runCaseAgent(t, caseAgentWorker(idle), tenant, kase.Id)
	if len(idle.Calls()) != 0 {
		t.Errorf("the agent ran past the day's steps")
	}
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE assist_suggestions SET created_at = created_at - interval '2 days' WHERE subject_id = $1", kase.Id); err != nil {
		t.Fatal(err)
	}

	// Closing: the case is closed and the agent stops.
	model = assist.NewStandIn("")
	model.Script(useTool("propose", map[string]any{"step": "close_case", "reason": "Solved.", "note": "Passport received."}))
	runCaseAgent(t, caseAgentWorker(model), tenant, kase.Id)
	steps = caseSteps(t, api, staff, tenant, kase.Id)
	requireStatus(t, call(t, api, staff, http.MethodPost, approvePath(tenant, steps[0].Id), nil), http.StatusOK)
	if c := decode[oapi.Case](t, call(t, api, staff, http.MethodGet, casePath(tenant, kase.Id), nil)); c.Status != oapi.CaseStatusClosed {
		t.Errorf("status = %s", c.Status)
	}
	if got := decode[oapi.CaseAgent](t, call(t, api, staff, http.MethodGet, agentPath(tenant, kase.Id), nil)); got.State != oapi.CaseAgentStateStopped {
		t.Errorf("agent after closing = %+v", got)
	}
	requireError(t, call(t, api, staff, http.MethodPut, agentPath(tenant, kase.Id), map[string]any{"state": "active"}), http.StatusUnprocessableEntity, apierror.ValidationFailed)

	audit := strings.Join(auditActions(t, tenant, owner), "\n")
	for _, want := range []string{"case_agent.started by " + staff.id.String(), "agency.created by " + owner.id.String(), "suggestion.approved by " + staff.id.String()} {
		if !strings.Contains(audit, want) {
			t.Errorf("audit log has no %q", want)
		}
	}
	if strings.Contains(audit, "passport") || strings.Contains(audit, "Alex") {
		t.Errorf("personal data in the audit log:\n%s", audit)
	}

	// Pausing: a change to the case queues nothing.
	other := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Pension question"})
	requireStatus(t, call(t, api, staff, http.MethodPut, agentPath(tenant, other.Id), map[string]any{"state": "active"}), http.StatusOK)
	if _, err := db.Superuser.Exec(t.Context(), "DELETE FROM river.river_job WHERE kind = 'assist.case_agent'"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, call(t, api, staff, http.MethodPut, agentPath(tenant, other.Id), map[string]any{"state": "paused"}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPost, casePath(tenant, other.Id)+"/notes", map[string]any{"body": "Called the pension office."}), http.StatusCreated)
	if n := queuedRuns(t, other.Id); n != 0 {
		t.Errorf("%d runs queued while paused", n)
	}
}

// TestCaseAgentRecordsConsent: the agent finds the constituent's consent in
// an email, and approving the step records it, dated the day the email came
// (decision 0101).
func TestCaseAgentRecordsConsent(t *testing.T) {
	api := newAPI(t, auth.Options{})
	inserterOf = inserter(t)
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "language": "en",
		"emails": []string{"alex@example.test"}})
	kase := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Pension stopped"})
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/case_agent", map[string]any{"enabled": true}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPut, agentPath(tenant, kase.Id), map[string]any{"state": "active"}), http.StatusOK)

	address := decode[oapi.CaseMailbox](t, call(t, api, staff, http.MethodGet, tenantPath(tenant)+"/case-mailbox", nil)).Address
	raw := bytes.ReplaceAll(forwarded("staff@example.test", address, fmt.Sprintf("Fwd: consent [Case #%d]", kase.Number)),
		[]byte("From Alex Example: my hydro bill is wrong."), []byte("From: Alex Example <alex@example.test>\r\n\r\nYes, you have my permission to act for me."))
	receive(t, newReceiver(), address, raw, passed)
	emails := listEmails(t, api, staff, tenant, "?case_id="+kase.Id.String())
	if len(emails) != 1 {
		t.Fatalf("%d emails on the case, want 1", len(emails))
	}

	propose := func() oapi.Suggestion {
		model := assist.NewStandIn("")
		model.Script(useTool("propose", map[string]any{"step": "record_consent", "reason": "They said yes.",
			"email_id": emails[0].Id, "quote": "you have my permission to act for me."}))
		runCaseAgent(t, caseAgentWorker(model), tenant, kase.Id)
		return caseSteps(t, api, staff, tenant, kase.Id)[0]
	}
	step := propose()
	consentOf := func() oapi.Case {
		return decode[oapi.Case](t, call(t, api, staff, http.MethodGet, casePath(tenant, kase.Id), nil))
	}
	if c := consentOf(); c.ConsentToAct != oapi.None {
		t.Errorf("recorded before anyone approved: %s", c.ConsentToAct)
	}
	// Volunteers see no steps, so none to approve.
	requireError(t, call(t, api, volunteer, http.MethodPost, approvePath(tenant, step.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireStatus(t, call(t, api, staff, http.MethodPost, approvePath(tenant, step.Id), nil), http.StatusOK)
	c := consentOf()
	if c.ConsentToAct != oapi.Written || c.ConsentToActOn == nil {
		t.Fatalf("consent = %s on %v", c.ConsentToAct, c.ConsentToActOn)
	}

	// Recorded by hand while the step waited: what the person wrote stands.
	requireStatus(t, call(t, api, staff, http.MethodPatch, casePath(tenant, kase.Id), map[string]any{"consent_to_act": "none"}), http.StatusOK)
	step = propose()
	requireStatus(t, call(t, api, staff, http.MethodPatch, casePath(tenant, kase.Id), map[string]any{"consent_to_act": "verbal"}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPost, approvePath(tenant, step.Id), nil), http.StatusOK)
	if c := consentOf(); c.ConsentToAct != oapi.Verbal {
		t.Errorf("consent = %s, want what was recorded by hand", c.ConsentToAct)
	}

	if audit := strings.Join(auditActions(t, tenant, owner), "\n"); strings.Contains(audit, "permission to act") {
		t.Errorf("the email's words are in the audit log:\n%s", audit)
	}
}
