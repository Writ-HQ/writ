package e2e

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/assist"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func approvePlanPath(tenantID uuid.UUID, c oapi.AskConversation, message int) string {
	return askPath(tenantID) + "/" + c.Id.String() + "/messages/" + c.Messages[message].Id.String() + "/approve"
}

// planEdits sends items as they were proposed.
func planEdits(items ...oapi.AskPlanItem) map[string]any {
	out := make([]map[string]any, len(items))
	for i, it := range items {
		out[i] = map[string]any{"id": it.Id, "text": it.Text, "assignee_id": it.AssigneeId, "due_on": it.DueOn}
	}
	return map[string]any{"items": out}
}

// Ask Writ prepares tasks, notes and lists, and does none of it until
// whoever asked approves (decision 0103).
func TestAskPlan(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "language": "fr"})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Sample", "language": "en"})
	passport := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Passport renewal stuck"})
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/ask", map[string]any{"enabled": true}), http.StatusOK)

	c := askWrit(t, api, staff, askPath(tenant), "Make me a task to call Alex in 3 days, note it on the case, and save a list of French speakers.")
	if c.Messages[0].Plan != nil {
		t.Fatalf("a plan before the answer: %+v", c.Messages[0].Plan)
	}
	due := time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly)
	french := map[string]any{"language": "fr"}
	task := map[string]any{"title": "Call [person:1] about case:1", "person": "person:1", "due_on": due}
	model := assist.NewStandIn("")
	model.Script(
		useTool("find_cases", map[string]any{}),
		// What it may not prepare is sent back to it.
		useTool("propose_plan", map[string]any{"tasks": []any{map[string]any{"title": "Call", "person": "person:9"}}}),
		useTool("propose_plan", map[string]any{"tasks": []any{map[string]any{"title": "Call", "due_on": "2020-01-01"}}}),
		useTool("propose_plan", map[string]any{"tasks": []any{map[string]any{"title": "Call about the 57 forms"}}}),
		useTool("propose_plan", map[string]any{"tasks": []any{map[string]any{"title": "Call", "assignee": "Example volunteer"}}}),
		useTool("propose_plan", map[string]any{"notes": []any{map[string]any{"case": "case:999", "text": "x"}}}),
		useTool("propose_plan", map[string]any{"lists": []any{map[string]any{"name": "Everyone", "people": map[string]any{}}}}),
		useTool("answer", map[string]any{"text": "I have prepared a task."}),
		useTool("propose_plan", map[string]any{
			"tasks": []any{task},
			"notes": []any{map[string]any{"case": "1", "text": "Alex will be called about the passport."}},
			"lists": []any{map[string]any{"name": "French speakers", "people": french}},
		}),
		useTool("answer", map[string]any{"text": "I created the task."}),
		useTool("answer", map[string]any{"text": "I have prepared 1 task, 1 note and 1 list for you to approve."}),
	)
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	results := toolResults(model)
	for i, want := range map[int]string{1: "person:9", 2: "today or later", 3: "57", 4: "may not take tasks", 5: "999", 6: "at least one filter", 7: "propose_plan first", 9: "until they approve"} {
		if !results[i].IsError || !strings.Contains(results[i].Content, want) {
			t.Errorf("result %d = %+v, want a refusal with %q", i, results[i], want)
		}
	}

	c = getAsk(t, api, staff, tenant, c.Id)
	plan := c.Messages[0].Plan
	if plan == nil || plan.Expired || len(plan.Items) != 3 {
		t.Fatalf("plan = %+v (%s)", plan, c.Messages[0].Status)
	}
	call1, note, list := plan.Items[0], plan.Items[1], plan.Items[2]
	if call1.Kind != oapi.AskPlanItemKindTask || call1.Text != "Call Alex Example about case 1" || *call1.PersonId != alex.Id || *call1.AssigneeId != staff.id || call1.DueOn.String() != due || call1.About != "Alex Example" {
		t.Errorf("task = %+v", call1)
	}
	if note.Kind != oapi.AskPlanItemKindCaseNote || *note.CaseId != passport.Id || *note.CaseNumber != 1 || note.About != "Passport renewal stuck" {
		t.Errorf("note = %+v", note)
	}
	if list.Kind != oapi.AskPlanItemKindList || *list.Matches != 1 || list.Filter.Language == nil {
		t.Errorf("list = %+v", list)
	}

	// Nothing is done by proposing it.
	count := func(sql string) int {
		t.Helper()
		var n int
		if err := db.Superuser.QueryRow(t.Context(), sql, tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	made := func() [3]int {
		return [3]int{count("SELECT count(*) FROM tasks WHERE tenant_id = $1"), count("SELECT count(*) FROM case_notes WHERE tenant_id = $1"), count("SELECT count(*) FROM lists WHERE tenant_id = $1")}
	}
	if got := made(); got != [3]int{} {
		t.Fatalf("before approving: %v tasks, notes and lists", got)
	}

	// Only whoever asked may approve, and only items of that plan.
	path := approvePlanPath(tenant, c, 0)
	all := planEdits(plan.Items...)
	requireError(t, call(t, api, owner, http.MethodPost, path, all), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, volunteer, http.MethodPost, path, all), http.StatusForbidden, apierror.PermissionDenied)
	other := newTeam(t, api)
	requireError(t, call(t, api, other.people["owner"], http.MethodPost, path, all), http.StatusNotFound, apierror.NotFound)
	stranger := call1
	stranger.Id = uuid.New()
	requireError(t, call(t, api, staff, http.MethodPost, path, planEdits(call1, stranger)), http.StatusNotFound, apierror.NotFound)
	requireStatus(t, call(t, api, staff, http.MethodPost, path, planEdits(call1, call1)), http.StatusBadRequest)
	blank := call1
	blank.Text = "  "
	requireStatus(t, call(t, api, staff, http.MethodPost, path, planEdits(blank)), http.StatusBadRequest)
	requireStatus(t, call(t, api, staff, http.MethodPost, path, map[string]any{"items": []any{}}), http.StatusBadRequest)
	if got := made(); got != [3]int{} {
		t.Fatalf("after refusals: %v tasks, notes and lists", got)
	}

	approve := func(items ...oapi.AskPlanItem) []oapi.AskPlanItem {
		t.Helper()
		rec := call(t, api, staff, http.MethodPost, path, planEdits(items...))
		requireStatus(t, rec, http.StatusOK)
		return decode[oapi.AskConversation](t, rec).Messages[0].Plan.Items
	}

	// Some of it, as changed; twice at once does it once.
	call1.Text, call1.AssigneeId, call1.DueOn = "Phone Alex", &owner.id, nil
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { call(t, api, staff, http.MethodPost, path, planEdits(call1)) })
	}
	wg.Wait()
	items := getAsk(t, api, staff, tenant, c.Id).Messages[0].Plan.Items
	if got := made(); got != [3]int{1, 0, 0} || items[0].Status != oapi.AskPlanItemStatusDone || items[0].MadeId == nil || items[1].Status != oapi.AskPlanItemStatusProposed {
		t.Fatalf("after the task: %v, %+v", got, items)
	}
	var title string
	var assignee uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(), "SELECT title, assignee_id FROM tasks WHERE id = $1 AND due_on IS NULL AND created_by = $2", *items[0].MadeId, staff.id).Scan(&title, &assignee); err != nil || title != "Phone Alex" || assignee != owner.id {
		t.Errorf("task %q for %s (%v)", title, assignee, err)
	}

	// One that is refused says why, the rest are done, and it can be sent
	// again.
	requireStatus(t, call(t, api, staff, http.MethodPost, listsPath(tenant), map[string]any{"name": "french SPEAKERS", "filter": map[string]any{}}), http.StatusCreated)
	call1.Text = "Changed after it was done"
	items = approve(list, note, call1)
	if items[0].Text != "Phone Alex" || items[1].Status != oapi.AskPlanItemStatusDone || items[2].Status != oapi.AskPlanItemStatusFailed || *items[2].Problem != oapi.AskPlanItemProblemNameTaken {
		t.Fatalf("after the rest: %+v", items)
	}
	list.Text = "French speakers, 2"
	if items = approve(list); items[2].Status != oapi.AskPlanItemStatusDone || items[2].Problem != nil {
		t.Errorf("tried again: %+v", items[2])
	}
	if got := made(); got != [3]int{1, 1, 2} {
		t.Errorf("made %v, want 1 task, 1 note and 2 lists", got)
	}
	audit := strings.Join(auditActions(t, tenant, owner), "\n")
	if !strings.Contains(audit, `assistant.plan_approved by `+staff.id.String()+` {"list": 1, "case_note": 1}`) || strings.Contains(audit, "Alex") {
		t.Errorf("audit log:\n%s", audit)
	}

	// A follow-up knows the plan and what became of it.
	c = askWrit(t, api, staff, askPath(tenant)+"/"+c.Id.String()+"/messages", "And a note that it is a passport case, and a task for someone else.")
	model = assist.NewStandIn("")
	model.Script(
		useTool("propose_plan", map[string]any{}),
		useTool("propose_plan", map[string]any{"lists": []any{map[string]any{"name": "Alex", "people": map[string]any{"search": "Alex"}}}}),
		useTool("propose_plan", map[string]any{
			"notes": []any{map[string]any{"case": "case:1", "text": "It is a passport case."}},
			"tasks": []any{map[string]any{"title": "Call Alex again", "person": "person:1"}, map[string]any{"title": "Call the office"}},
		}),
		useTool("answer", map[string]any{"text": "I prepared them."}),
	)
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"empty", "not by names"} {
		if got := toolResults(model)[i]; !got.IsError || !strings.Contains(got.Content, want) {
			t.Errorf("result %d = %+v, want a refusal with %q", i, got, want)
		}
	}
	if prompt := model.Calls()[0].Messages[0].Parts[0].Text; !strings.Contains(prompt, `task "Phone Alex", person person:1, assignee`) || !strings.Contains(prompt, "approved and done") {
		t.Errorf("prompt = %s", prompt)
	}
	c = getAsk(t, api, staff, tenant, c.Id)
	path = approvePlanPath(tenant, c, 1)
	next := c.Messages[1].Plan.Items

	// What a plan is about may be gone by the time it is approved, and a
	// member may have left.
	requireStatus(t, call(t, api, owner, http.MethodDelete, casePath(tenant, passport.Id), nil), http.StatusNoContent)
	next[1].AssigneeId = &volunteer.id
	rec := call(t, api, staff, http.MethodPost, path, planEdits(next...))
	requireStatus(t, rec, http.StatusOK)
	got := decode[oapi.AskConversation](t, rec).Messages[1].Plan.Items
	var problems []string
	for _, it := range got {
		p := string(it.Status)
		if it.Problem != nil {
			p = string(*it.Problem)
		}
		problems = append(problems, string(it.Kind)+" "+p)
	}
	if s := strings.Join(problems, ", "); s != "task done, task assignee, case_note gone" {
		t.Errorf("items = %s", s)
	}

	// A plan is over after seven days.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE ask_messages SET answered_at = now() - interval '8 days' WHERE conversation_id = $1", c.Id); err != nil {
		t.Fatal(err)
	}
	requireError(t, call(t, api, staff, http.MethodPost, path, planEdits(next[1])), http.StatusConflict, apierror.Conflict)
	if !getAsk(t, api, staff, tenant, c.Id).Messages[1].Plan.Expired {
		t.Error("the plan is not marked as over")
	}
}
