package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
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
	"github.com/Writ-HQ/writ/api/internal/geo"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tasks"
	"github.com/Writ-HQ/writ/api/internal/tenants"
	"github.com/Writ-HQ/writ/api/internal/timeline"
)

func askPath(tenantID uuid.UUID) string { return tenantPath(tenantID) + "/ask" }

func askWorker(model assist.Model) *assist.AskWorker {
	return &assist.AskWorker{DB: db.App, Model: model, Monthly: 1_000_000, Services: assist.AskServices{
		Tenants: tenants.NewService(db.App, tenants.Options{}), People: contacts.NewService(db.App, testErasureKey), Cases: cases.NewService(db.App),
		Tasks: tasks.NewService(db.App), Places: geo.NewService(db.App), Timeline: timeline.NewService(db.App),
	}}
}

func askWrit(t *testing.T, api http.Handler, as person, path, question string) oapi.AskConversation {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, path, map[string]any{"question": question})
	requireStatus(t, rec, http.StatusAccepted)
	return decode[oapi.AskConversation](t, rec)
}

// answerAsk works the last question's job.
func answerAsk(t *testing.T, w *assist.AskWorker, attempt int, tenantID uuid.UUID, as person, c oapi.AskConversation) error {
	t.Helper()
	args := assist.AskArgs{TenantID: tenantID, UserID: as.id, ConversationID: c.Id, MessageID: c.Messages[len(c.Messages)-1].Id}
	return w.Work(t.Context(), &river.Job[assist.AskArgs]{JobRow: &rivertype.JobRow{Attempt: attempt}, Args: args})
}

func getAsk(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.AskConversation {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, askPath(tenantID)+"/"+id.String(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AskConversation](t, rec)
}

// toolResults are what the tools told the model, in order.
func toolResults(model *assist.StandIn) []assist.ToolResult {
	calls := model.Calls()
	var out []assist.ToolResult
	for _, m := range calls[len(calls)-1].Messages {
		for _, p := range m.Parts {
			if p.ToolResult != nil {
				out = append(out, *p.ToolResult)
			}
		}
	}
	return out
}

// found reads a tool's JSON out of its marks.
func found(t *testing.T, r assist.ToolResult) map[string]any {
	t.Helper()
	start, end := strings.Index(r.Content, "{"), strings.LastIndex(r.Content, "}")
	var out map[string]any
	if r.IsError || start < 0 || json.Unmarshal([]byte(r.Content[start:end+1]), &out) != nil {
		t.Fatalf("tool result = %+v", r)
	}
	return out
}

func TestAskWrit(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	other := newTeam(t, api)
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "language": "fr", "emails": []string{"alex@example.test"}})
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Sample", "language": "en"})
	passport := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Passport renewal stuck"})
	openCase(t, api, staff, tenant, map[string]any{"person_id": sam.Id, "summary": "Pension stopped"})
	theirs := addPerson(t, api, other.people["staff"], other.tenant.Id, map[string]any{"first_name": "Alex", "last_name": "Elsewhere", "language": "fr"})
	openCase(t, api, other.people["staff"], other.tenant.Id, map[string]any{"person_id": theirs.Id, "summary": "Someone else's case"})
	requireStatus(t, call(t, api, staff, http.MethodPost, tasksPath(tenant), map[string]any{"title": "Call the passport office", "person_id": alex.Id}), http.StatusCreated)

	question := map[string]any{"question": "Which French speakers have a case?"}
	requireError(t, call(t, api, staff, http.MethodPost, askPath(tenant), question), http.StatusConflict, apierror.AssistantOff)
	if page := decode[oapi.AskConversationPage](t, call(t, api, staff, http.MethodGet, askPath(tenant), nil)); page.Enabled || len(page.Data) != 0 {
		t.Errorf("before turning on: %+v", page)
	}
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/ask", map[string]any{"enabled": true}), http.StatusOK)
	requireError(t, call(t, api, volunteer, http.MethodPost, askPath(tenant), question), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, askPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, other.people["owner"], http.MethodPost, askPath(tenant), question), http.StatusNotFound, apierror.NotFound)
	requireStatus(t, call(t, api, staff, http.MethodPost, askPath(tenant), map[string]any{"question": "  "}), http.StatusBadRequest)

	c := askWrit(t, api, staff, askPath(tenant), "Which French speakers have a case?")
	if len(c.Messages) != 1 || c.Messages[0].Status != oapi.AskStatusPending || !c.CanAsk {
		t.Fatalf("asked = %+v", c)
	}
	path := askPath(tenant) + "/" + c.Id.String()
	requireError(t, call(t, api, staff, http.MethodPost, path+"/messages", question), http.StatusConflict, apierror.Conflict)

	// It looks things up as the member, in their workspace; an invented
	// number and an invented record are sent back to it.
	model := assist.NewStandIn("")
	model.Script(
		useTool("find_cases", map[string]any{"status": "not_closed", "people": map[string]any{"language": "fr"}, "topic": ""}),
		useTool("answer", map[string]any{"text": "There are 57 of them."}),
		useTool("answer", map[string]any{"text": "See [case:999]."}),
		useTool("read_case", map[string]any{"case": "case:1"}),
		useTool("read_person", map[string]any{"person": "person:1"}),
		useTool("find_tasks", map[string]any{"assignee": "me"}),
		useTool("find_cases", map[string]any{"topic": "Visas"}),
		useTool("answer", map[string]any{"text": "1 person: [person:1], waiting on [case:1]."}),
	)
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	results := toolResults(model)
	if len(results) != 7 {
		t.Fatalf("%d tool results, want 7: %+v", len(results), results)
	}
	if got := found(t, results[0]); got["total"] != 1.0 || strings.Contains(results[0].Content, "Pension") || strings.Contains(results[0].Content, "Elsewhere") {
		t.Errorf("find_cases = %v", got)
	}
	for i, want := range map[int]string{1: "57", 2: "case:999"} {
		if !results[i].IsError || !strings.Contains(results[i].Content, want) {
			t.Errorf("result %d = %+v, want a refusal naming %s", i, results[i], want)
		}
	}
	// A topic there is none of is said, and the search goes on without it.
	if got := found(t, results[6]); got["total"] != 2.0 || !strings.Contains(fmt.Sprint(got["note"]), "Visas") {
		t.Errorf("find_cases with no such topic = %v", got)
	}
	if got := found(t, results[3]); got["summary"] != "Passport renewal stuck" || got["status"] != "open" {
		t.Errorf("read_case = %v", got)
	}
	if got := found(t, results[4]); got["cases_total"] != 1.0 || len(got["open_tasks"].([]any)) != 1 || len(got["latest_activity"].([]any)) == 0 {
		t.Errorf("read_person = %v", got)
	}
	if got := found(t, results[5]); got["total"] != 1.0 {
		t.Errorf("find_tasks = %v", got)
	}

	c = getAsk(t, api, staff, tenant, c.Id)
	msg := c.Messages[0]
	if msg.Status != oapi.AskStatusAnswered || msg.Answer != "1 person: [person:1], waiting on [case:1]." || msg.AnsweredAt == nil ||
		len(msg.Records) != 2 || len(msg.Steps) != 5 || msg.Steps[0].Kind != oapi.AskStepKindCases || msg.Steps[0].Found != 1 {
		t.Fatalf("answered = %+v", msg)
	}
	for _, r := range msg.Records {
		switch {
		case r.Kind == oapi.AskRecordKindPerson && (r.Id != alex.Id || r.Label != "Alex Example"),
			r.Kind == oapi.AskRecordKindCase && (r.Id != passport.Id || r.Label != "Passport renewal stuck"):
			t.Errorf("record = %+v", r)
		}
	}

	// A follow-up knows what was said, and may name those records again.
	c = askWrit(t, api, staff, path+"/messages", "Who are they again?")
	model = assist.NewStandIn("")
	model.Script(useTool("answer", map[string]any{"text": "[person:1]."}))
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	if task := model.Calls()[0].Messages[0].Parts[0].Text; !strings.Contains(task, "person:1 is Alex Example") || !strings.Contains(task, "Which French speakers") {
		t.Errorf("task = %s", task)
	}
	if got := getAsk(t, api, staff, tenant, c.Id).Messages[1]; got.Status != oapi.AskStatusAnswered || len(got.Records) != 1 || got.Records[0].Id != alex.Id {
		t.Errorf("follow-up = %+v", got)
	}

	// Nobody else sees it: not the owner, not another workspace.
	for _, p := range []person{owner, admin} {
		requireError(t, call(t, api, p, http.MethodGet, path, nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, p, http.MethodPost, path+"/messages", question), http.StatusNotFound, apierror.NotFound)
		if page := decode[oapi.AskConversationPage](t, call(t, api, p, http.MethodGet, askPath(tenant), nil)); !page.Enabled || len(page.Data) != 0 {
			t.Errorf("another member's list = %+v", page)
		}
	}
	if page := decode[oapi.AskConversationPage](t, call(t, api, staff, http.MethodGet, askPath(tenant), nil)); len(page.Data) != 1 || page.Data[0].Question != "Which French speakers have a case?" {
		t.Errorf("list = %+v", page)
	}

	audit := strings.Join(auditActions(t, tenant, owner), "\n")
	if !strings.Contains(audit, `assistant.asked by `+staff.id.String()+` {"assistant": "ask"}`) || strings.Contains(audit, "French") {
		t.Errorf("audit log:\n%s", audit)
	}
	var people []uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(), "SELECT person_ids FROM ask_conversations WHERE id = $1", c.Id).Scan(&people); err != nil {
		t.Fatal(err)
	}
	if len(people) != 2 || !slices.Contains(people, alex.Id) {
		t.Errorf("person_ids = %v, want everyone the searches showed", people)
	}
}

// downModel is a provider that is busy.
type downModel struct{}

func (downModel) Respond(context.Context, assist.Request) (assist.Response, error) {
	return assist.Response{}, assist.ErrThrottled
}

func TestAskWritFails(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff := tm.people["owner"], tm.people["staff"]
	tenant := tm.tenant.Id
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/ask", map[string]any{"enabled": true}), http.StatusOK)
	statusOf := func(as person, c oapi.AskConversation) oapi.AskStatus {
		return getAsk(t, api, as, tenant, c.Id).Messages[0].Status
	}

	// No answer it can stand behind.
	c := askWrit(t, api, staff, askPath(tenant), "How many?")
	guess := assist.Response{StopReason: assist.StopEndTurn, Parts: []assist.Part{{Text: "About 400."}}}
	model := assist.NewStandIn("")
	model.Script(guess, guess)
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(staff, c); got != oapi.AskStatusFailed || len(model.Calls()) != 2 {
		t.Errorf("status = %s after %d calls, want failed after 2", got, len(model.Calls()))
	}

	// A guess, then an answer that holds.
	c = askWrit(t, api, staff, askPath(tenant), "How many?")
	model = assist.NewStandIn("")
	model.Script(guess, assist.Response{StopReason: assist.StopEndTurn, Parts: []assist.Part{{Text: "How many of what?"}}})
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(staff, c); got != oapi.AskStatusAnswered {
		t.Errorf("status = %s after a second try", got)
	}

	// Plain words are checked too, and taken when they hold.
	c = askWrit(t, api, staff, askPath(tenant), "What do you do?")
	model = assist.NewStandIn("")
	model.Script(assist.Response{StopReason: assist.StopEndTurn, Parts: []assist.Part{{Text: "I answer questions."}}})
	if err := answerAsk(t, askWorker(model), 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(staff, c); got != oapi.AskStatusAnswered {
		t.Errorf("status = %s", got)
	}

	// The month's allowance is used.
	c = askWrit(t, api, staff, askPath(tenant), "How many?")
	w := askWorker(assist.NewStandIn(""))
	w.Monthly = 1
	if err := answerAsk(t, w, 1, tenant, staff, c); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(staff, c); got != oapi.AskStatusOverAllowance {
		t.Errorf("status = %s", got)
	}

	// A provider that is down is tried again, then the question ends.
	c = askWrit(t, api, staff, askPath(tenant), "How many?")
	down := askWorker(downModel{})
	if err := answerAsk(t, down, 1, tenant, staff, c); !errors.Is(err, assist.ErrThrottled) || statusOf(staff, c) != oapi.AskStatusPending {
		t.Errorf("first attempt: %v", err)
	}
	if err := answerAsk(t, down, 3, tenant, staff, c); err == nil || statusOf(staff, c) != oapi.AskStatusFailed {
		t.Errorf("last attempt: %v", err)
	}

	// Turned off, or no longer allowed, before the job ran.
	c = askWrit(t, api, staff, askPath(tenant), "How many?")
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/ask", map[string]any{"enabled": false}), http.StatusOK)
	quiet := assist.NewStandIn("")
	if err := answerAsk(t, askWorker(quiet), 1, tenant, staff, c); err != nil || len(quiet.Calls()) != 0 || statusOf(staff, c) != oapi.AskStatusFailed {
		t.Errorf("after turning off: %v, %d calls", err, len(quiet.Calls()))
	}
	requireStatus(t, call(t, api, owner, http.MethodPut, assistantsPath(tenant)+"/ask", map[string]any{"enabled": true}), http.StatusOK)
	c = askWrit(t, api, staff, askPath(tenant), "How many?")
	requireStatus(t, call(t, api, owner, http.MethodPatch, tenantPath(tenant)+"/members/"+tm.ids["staff"].String(), map[string]any{"role": "volunteer"}), http.StatusOK)
	if err := answerAsk(t, askWorker(quiet), 1, tenant, staff, c); err != nil || len(quiet.Calls()) != 0 {
		t.Errorf("after losing the role: %v, %d calls", err, len(quiet.Calls()))
	}

	// Fifty a day, and twenty in a conversation.
	c = askWrit(t, api, owner, askPath(tenant), "One")
	fill := func(n int, conversation uuid.UUID) {
		t.Helper()
		if _, err := db.Superuser.Exec(t.Context(), `INSERT INTO ask_messages (tenant_id, user_id, conversation_id, question, status, answered_at)
			SELECT $1, $2, $3, 'x', 'failed', now() FROM generate_series(1, $4::int)`, tenant, owner.id, conversation, n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE ask_messages SET status = 'failed', answered_at = now() WHERE conversation_id = $1", c.Id); err != nil {
		t.Fatal(err)
	}
	fill(assist.AskPerConversation-1, c.Id)
	if got := getAsk(t, api, owner, tenant, c.Id); got.CanAsk {
		t.Error("a full conversation takes questions")
	}
	requireError(t, call(t, api, owner, http.MethodPost, askPath(tenant)+"/"+c.Id.String()+"/messages", map[string]any{"question": "x"}), http.StatusConflict, apierror.Conflict)
	fill(assist.AskPerDay-assist.AskPerConversation, c.Id)
	requireError(t, call(t, api, owner, http.MethodPost, askPath(tenant), map[string]any{"question": "x"}), http.StatusTooManyRequests, apierror.RateLimited)
}

// The case search counts everything that matches, whatever it shows.
func TestFindCases(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "language": "fr"})
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "language": "en"})
	ids := map[string]uuid.UUID{}
	for i, name := range []string{"old", "late", "new"} {
		who := alex.Id
		body := map[string]any{"summary": name}
		if name == "new" {
			who = sam.Id
		}
		if name == "late" {
			body["due_on"] = "2020-01-01"
		}
		body["person_id"] = who
		k := openCase(t, api, staff, tenant, body)
		ids[name] = k.Id
		if _, err := db.Superuser.Exec(t.Context(), "UPDATE cases SET created_at = now() - make_interval(days => $2) WHERE id = $1", k.Id, 60-30*i); err != nil {
			t.Fatal(err)
		}
	}
	svc := cases.NewService(db.App)
	user := auth.User{ID: staff.id}
	m, err := tenants.NewService(db.App, tenants.Options{}).Resolve(t.Context(), user, tenant)
	if err != nil {
		t.Fatal(err)
	}
	days := func(n int) *time.Time { d := m.Tenant.Today(time.Now()).AddDate(0, 0, -n); return &d }
	one := int64(1)
	for name, tc := range map[string]struct {
		q    cases.Query
		want string
	}{
		"all, newest first": {cases.Query{}, "new late old"},
		"oldest first":      {cases.Query{Order: cases.OrderOldest}, "old late new"},
		"by due date":       {cases.Query{Order: cases.OrderDue}, "late new old"},
		"overdue":           {cases.Query{Overdue: true}, "late"},
		"opened by a day":   {cases.Query{OpenedTo: days(30)}, "late old"},
		"opened between":    {cases.Query{OpenedFrom: days(30), OpenedTo: days(30)}, "late"},
		"these people":      {cases.Query{PersonIDs: []uuid.UUID{sam.Id}}, "new"},
		"no people":         {cases.Query{PersonIDs: []uuid.UUID{}}, ""},
		"by number":         {cases.Query{Number: &one}, "old"},
		"closed":            {cases.Query{ClosedFrom: days(1)}, ""},
	} {
		got, err := svc.Find(t.Context(), user, m, tc.q, 2)
		if err != nil {
			t.Fatal(name, err)
		}
		want := strings.Fields(tc.want)
		if got.Total != len(want) || len(got.Cases) != min(2, len(want)) || got.ByStatus[cases.StatusOpen] != len(want) {
			t.Errorf("%s: total %d, %d shown, %v; want %s", name, got.Total, len(got.Cases), got.ByStatus, tc.want)
			continue
		}
		// Alex has the old and the late case.
		if people := min(len(want), 2); name != "opened by a day" && got.People != people || name == "opened by a day" && got.People != 1 {
			t.Errorf("%s: %d people", name, got.People)
		}
		for i, c := range got.Cases {
			if c.ID != ids[want[i]] {
				t.Errorf("%s: case %d is %s, want %s", name, i, c.Summary, want[i])
			}
		}
	}
	people := contacts.NewService(db.App, testErasureKey)
	got, err := people.Find(t.Context(), user, m, contacts.ListFilter{Language: "fr"}, "al", 5)
	if err != nil || len(got.IDs) != 1 || got.IDs[0] != alex.Id || len(got.People) != 1 || got.More {
		t.Errorf("people = %+v, %v", got, err)
	}
	// A volunteer may not search either.
	m.Role = tenants.Role("volunteer")
	if _, err := svc.Find(t.Context(), user, m, cases.Query{}, 1); !errors.Is(err, cases.ErrForbidden) {
		t.Errorf("volunteer finding cases: %v", err)
	}
	if _, err := people.Find(t.Context(), user, m, contacts.ListFilter{}, "", 1); !errors.Is(err, contacts.ErrForbidden) {
		t.Errorf("volunteer finding people: %v", err)
	}
}
