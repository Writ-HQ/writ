package e2e

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func bounce(t *testing.T, tenantID, userID uuid.UUID, address string) {
	t.Helper()
	if err := database.WithTenant(t.Context(), db.App, tenantID, userID, func(tx pgx.Tx) error {
		_, err := messaging.SuppressImported(t.Context(), tx, tenantID, []string{address})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// Ask Writ writes one email a person, leaves out those who may not be
// emailed, and sends none until whoever asked approves, from their own
// mailbox (decision 0104).
func TestAskPlanEmails(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	seen := map[string]uuid.UUID{}
	refs := []any{}
	for i, p := range []struct{ first, language, email string }{
		{"Alex", "en", "alex@example.test"}, {"Luc", "fr", "luc@example.test"}, {"Kim", "en", "kim@example.test"},
		{"Bo", "en", "bo@example.test"}, {"Pat", "en", ""}, {"Sam", "en", "sam@example.test"},
	} {
		body := map[string]any{"first_name": p.first, "last_name": "Example", "language": p.language}
		if p.email != "" {
			body["emails"] = []string{p.email}
		}
		who := addPerson(t, api, staff, tenant, body)
		seen[p.first] = who.Id
		openCase(t, api, staff, tenant, map[string]any{"person_id": who.Id, "summary": "Passport " + p.first})
		refs = append(refs, fmt.Sprintf("case:%d", i+1))
	}
	optOut := func(who string) {
		t.Helper()
		requireStatus(t, call(t, api, staff, http.MethodPost, "/v1/tenants/"+tenant.String()+"/people/"+seen[who].String()+"/consent",
			map[string]any{"channel": "email", "status": "opted_out", "source": "phone_call"}), http.StatusCreated)
	}
	optOut("Kim")
	bounce(t, tenant, staff.id, "bo@example.test")
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/ask", map[string]any{"enabled": true}), http.StatusOK)

	message := func(to ...any) map[string]any {
		return map[string]any{"emails": []any{map[string]any{
			"to": to, "subject_en": "Your case {case_number}", "text_en": "Hello {first_name},\n\nWe are on it.\n\n{my_name}",
			"subject_fr": "Votre dossier {case_number}", "text_fr": "Bonjour {first_name},\n\nNous y travaillons.\n\n{my_name}",
		}}}
	}
	c := askWrit(t, api, staff, askPath(tenant), "Email everyone with a passport case that we are on it.")
	model := assist.NewStandIn("")
	model.Script(
		useTool("find_cases", map[string]any{}),
		useTool("propose_plan", map[string]any{"tasks": []any{map[string]any{"title": "Call"}}}),
		useTool("propose_plan", message()),
		useTool("propose_plan", map[string]any{"emails": []any{message("case:1")["emails"].([]any)[0], message("case:1")["emails"].([]any)[0]}}),
		useTool("propose_plan", message(refs...)),
		useTool("answer", map[string]any{"text": "I have emailed them."}),
		useTool("answer", map[string]any{"text": "I prepared 3 emails for you to approve. Kim, Bo and Pat are left out."}),
	)
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	results := toolResults(model)
	for i, want := range map[int]string{1: "only what they asked for", 2: "to is empty", 3: "two messages", 5: "until they approve"} {
		if !results[i].IsError || !strings.Contains(results[i].Content, want) {
			t.Errorf("result %d = %+v, want a refusal with %q", i, results[i], want)
		}
	}
	if got := results[4].Content; !strings.Contains(got, "opted out") || !strings.Contains(got, "bounced") || !strings.Contains(got, "no email address") {
		t.Errorf("the tool says %s", got)
	}

	c = getAsk(t, api, staff, tenant, c.Id)
	plan := c.Messages[0].Plan
	if plan == nil || len(plan.Items) != 6 {
		t.Fatalf("plan = %+v (%s)", plan, c.Messages[0].Status)
	}
	alex, luc, sam := plan.Items[0], plan.Items[1], plan.Items[5]
	if alex.Kind != oapi.AskPlanItemKindEmail || *alex.To != "alex@example.test" || *alex.Subject != "Your case 1" || !strings.HasPrefix(alex.Text, "Hello Alex,") ||
		!strings.HasSuffix(alex.Text, "Example staff") || *alex.PersonId != seen["Alex"] || *alex.CaseNumber != 1 || alex.About != "Alex Example" {
		t.Errorf("email = %+v", alex)
	}
	if *luc.Subject != "Votre dossier 2" || !strings.HasPrefix(luc.Text, "Bonjour Luc,") {
		t.Errorf("French email = %+v", luc)
	}
	for i, want := range map[int]oapi.AskPlanItemProblem{2: oapi.AskPlanItemProblemRefusesEmail, 3: oapi.AskPlanItemProblemBounced, 4: oapi.AskPlanItemProblemNoAddress} {
		if it := plan.Items[i]; it.Status != oapi.AskPlanItemStatusLeftOut || it.Problem == nil || *it.Problem != want || it.To != nil || it.Text != "" {
			t.Errorf("item %d = %+v, want left out: %s", i, it, want)
		}
	}

	edits := func(items ...oapi.AskPlanItem) map[string]any {
		out := planEdits(items...)
		for i, it := range items {
			if it.Subject != nil {
				out["items"].([]map[string]any)[i]["subject"] = *it.Subject
			}
		}
		return out
	}
	queued := func() (n int) {
		t.Helper()
		if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM mailbox_emails e JOIN river.river_job j ON j.args->>'email_id' = e.id::text WHERE e.tenant_id = $1", tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	path := approvePlanPath(tenant, c, 0)
	requireError(t, call(t, api, staff, http.MethodPost, path, edits(alex)), http.StatusConflict, apierror.MailboxRequired)
	mailbox := seedOwnMailbox(t, tenant, staff.id)
	setMailbox := func(sql string) {
		t.Helper()
		if _, err := db.Superuser.Exec(t.Context(), "UPDATE mailboxes SET "+sql+" WHERE id = $1", mailbox); err != nil {
			t.Fatal(err)
		}
	}
	setMailbox("needs_reconnect_since = now()")
	requireError(t, call(t, api, staff, http.MethodPost, path, edits(alex)), http.StatusConflict, apierror.MailboxNeedsReconnect)
	setMailbox("needs_reconnect_since = NULL")
	left := plan.Items[2]
	left.Text = "Write to Kim all the same"
	requireStatus(t, call(t, api, staff, http.MethodPost, path, edits(left)), http.StatusBadRequest)
	noSubject := alex
	noSubject.Subject = nil
	requireStatus(t, call(t, api, staff, http.MethodPost, path, edits(noSubject)), http.StatusBadRequest)
	if n := queued(); n != 0 {
		t.Fatalf("%d emails queued before approving", n)
	}

	// As changed, once, however often it is approved; one who opted out
	// since the plan was made gets nothing.
	subject := "About your passport"
	alex.Subject, alex.Text = &subject, "Hello Alex. It is on its way."
	optOut("Sam")
	for range 2 {
		requireStatus(t, call(t, api, staff, http.MethodPost, path, edits(alex, sam)), http.StatusOK)
	}
	items := getAsk(t, api, staff, tenant, c.Id).Messages[0].Plan.Items
	if items[0].Status != oapi.AskPlanItemStatusDone || items[0].MadeId == nil || items[5].Status != oapi.AskPlanItemStatusFailed || *items[5].Problem != oapi.AskPlanItemProblemRefusesEmail ||
		items[1].Status != oapi.AskPlanItemStatusProposed {
		t.Fatalf("after approving: %+v", items)
	}
	if n := queued(); n != 1 {
		t.Errorf("%d emails queued, want 1", n)
	}
	var to, gotSubject, body string
	var caseID, writer uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(), "SELECT to_address, subject, body, case_id, user_id FROM mailbox_emails WHERE id = $1", *items[0].MadeId).Scan(&to, &gotSubject, &body, &caseID, &writer); err != nil ||
		to != "alex@example.test" || gotSubject != subject || body != alex.Text || caseID != *alex.CaseId || writer != staff.id {
		t.Errorf("queued to %q %q %q for case %s by %s (%v)", to, gotSubject, body, caseID, writer, err)
	}
	audit := strings.Join(auditActions(t, tenant, owner), "\n")
	if !strings.Contains(audit, `assistant.plan_approved by `+staff.id.String()+` {"email": 2}`) || strings.Contains(audit, "alex@") {
		t.Errorf("audit log:\n%s", audit)
	}

	// Their address changed: it is not sent to the old one.
	requireStatus(t, call(t, api, staff, http.MethodPatch, "/v1/tenants/"+tenant.String()+"/people/"+seen["Luc"].String(), map[string]any{"emails": []string{"new@example.test"}}), http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPost, path, edits(luc)), http.StatusOK)
	if it := getAsk(t, api, staff, tenant, c.Id).Messages[0].Plan.Items[1]; it.Problem == nil || *it.Problem != oapi.AskPlanItemProblemNoAddress {
		t.Errorf("after the address changed: %+v", it)
	}

	// Changing them again starts from the words there are.
	c = askWrit(t, api, staff, askPath(tenant)+"/"+c.Id.String()+"/messages", "Make it shorter.")
	model = assist.NewStandIn("")
	model.Script(useTool("answer", map[string]any{"text": "I cannot find a way to shorten it."}))
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	if prompt := model.Calls()[0].Messages[0].Parts[0].Text; !strings.Contains(prompt, `subject "About your passport"`) || !strings.Contains(prompt, "left out: they opted out of email") {
		t.Errorf("prompt = %s", prompt)
	}
}

// More people than a plan holds is a mailing, not a plan of emails.
func TestAskPlanTooManyEmails(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, tenant := tm.people["staff"], tm.tenant.Id
	refs := make([]any, 25)
	for i := range 26 {
		addPerson(t, api, staff, tenant, map[string]any{"first_name": fmt.Sprintf("Person%c", 'A'+i), "last_name": "Example", "language": "en", "emails": []string{fmt.Sprintf("p%d@example.test", i)}})
	}
	for i := range refs {
		refs[i] = fmt.Sprintf("person:%d", i+1)
	}
	requireStatus(t, call(t, api, tm.people["owner"], http.MethodPut, assistantsPath(tenant)+"/ask", map[string]any{"enabled": true}), http.StatusOK)
	c := askWrit(t, api, staff, askPath(tenant), "Email everyone that the office is closed.")
	model := assist.NewStandIn("")
	model.Script(
		useTool("find_people", map[string]any{}),
		useTool("propose_plan", map[string]any{"emails": []any{map[string]any{"to": refs, "subject_en": "Closed", "text_en": "We are closed."}}}),
		useTool("answer", map[string]any{"text": "I cannot do that here: 26 people is a mailing, which you write under Email."}),
	)
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	if got := toolResults(model)[1]; !got.IsError || !strings.Contains(got.Content, "mailing") {
		t.Errorf("result = %+v", got)
	}
	if m := getAsk(t, api, staff, tenant, c.Id).Messages[0]; m.Status != oapi.AskStatusAnswered || m.Plan != nil {
		t.Errorf("answer = %+v", m)
	}
}
