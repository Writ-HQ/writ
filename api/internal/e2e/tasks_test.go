package e2e

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func tasksPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/tasks"
}

func taskPath(tenantID, taskID uuid.UUID) string {
	return tasksPath(tenantID) + "/" + taskID.String()
}

func addTask(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Task {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, tasksPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Task](t, rec)
}

func changeTask(t *testing.T, api http.Handler, as person, tenantID, taskID uuid.UUID, body map[string]any) oapi.Task {
	t.Helper()
	rec := call(t, api, as, http.MethodPatch, taskPath(tenantID, taskID), body)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Task](t, rec)
}

// listTasks follows every page of a task list and returns the titles.
func listTasks(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query url.Values) []oapi.Task {
	t.Helper()
	var out []oapi.Task
	for range 100 {
		rec := call(t, api, as, http.MethodGet, tasksPath(tenantID)+"?"+query.Encode(), nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.TaskPage](t, rec)
		out = append(out, page.Data...)
		if page.Page.NextCursor == nil {
			return out
		}
		query.Set("cursor", *page.Page.NextCursor)
	}
	t.Fatal("the task list does not end")
	return nil
}

func titles(tasks []oapi.Task) string {
	out := make([]string, len(tasks))
	for i, task := range tasks {
		out[i] = task.Title
	}
	return strings.Join(out, ", ")
}

func TestTasks(t *testing.T) {
	api := newAPI(t, auth.Options{})
	// Noon in Toronto: the tenant's today is 15 June 2030.
	api.SetCaseClock(time.Date(2030, 6, 15, 16, 0, 0, 0, time.UTC))
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})

	// Who may, and what is checked.
	requireError(t, call(t, api, volunteer, http.MethodGet, tasksPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPost, tasksPath(tenant), map[string]any{"title": "x"}), http.StatusForbidden, apierror.PermissionDenied)
	for field, body := range map[string]map[string]any{
		"title":       {"title": "  "},
		"person_id":   {"title": "x", "person_id": uuid.New()},
		"assignee_id": {"title": "x", "assignee_id": volunteer.id},
		"due_on":      {"title": "x", "due_on": "1999-12-31"},
	} {
		requireActivityField(t, call(t, api, staff, http.MethodPost, tasksPath(tenant), body), field)
	}
	requireActivityField(t, call(t, api, staff, http.MethodPost, tasksPath(tenant), map[string]any{"title": "Two\nlines"}), "title")
	requireActivityField(t, call(t, api, staff, http.MethodPost, tasksPath(tenant), map[string]any{"title": "x", "assignee_id": uuid.New()}), "assignee_id")

	// For the caller unless someone else is named.
	callBack := addTask(t, api, staff, tenant, map[string]any{
		"title": " Call Alex back ", "notes": "About the garden.\nAfter four.", "person_id": alex.Id, "due_on": "2030-06-14",
	})
	if callBack.Title != "Call Alex back" || callBack.Notes != "About the garden.\nAfter four." || callBack.Assignee == nil ||
		callBack.Assignee.Id != staff.id || callBack.Assignee.DisplayName != "Example staff" || callBack.CreatedBy == nil ||
		callBack.CreatedBy.Id != staff.id || callBack.Person == nil || callBack.Person.Id != alex.Id ||
		callBack.Person.FirstName != "Alex" || callBack.Person.Deleted || !callBack.Overdue || callBack.Done ||
		callBack.DueOn == nil || callBack.DueOn.String() != "2030-06-14" || callBack.DoneAt != nil || callBack.DoneBy != nil {
		t.Errorf("added = %+v", callBack)
	}
	stamps := addTask(t, api, staff, tenant, map[string]any{"title": "Order stamps", "assignee_id": admin.id, "due_on": "2030-06-15"})
	if stamps.Overdue || stamps.Person != nil || stamps.Assignee == nil || stamps.Assignee.Id != admin.id {
		t.Errorf("due today = %+v", stamps)
	}
	flyers := addTask(t, api, staff, tenant, map[string]any{"title": "Print flyers"})
	posters := addTask(t, api, admin, tenant, map[string]any{"title": "Hang posters", "due_on": "2030-07-01"})
	posters = changeTask(t, api, admin, tenant, posters.Id, map[string]any{"clear": []string{"assignee_id"}})
	if posters.Assignee != nil || posters.DueOn == nil {
		t.Errorf("unassigned = %+v", posters)
	}

	// Open tasks, soonest due first and no date last.
	if got := titles(listTasks(t, api, staff, tenant, url.Values{})); got != "Call Alex back, Order stamps, Hang posters, Print flyers" {
		t.Errorf("open tasks = %s", got)
	}
	for query, want := range map[string]string{
		"mine=true":                        "Call Alex back, Print flyers",
		"assignee_id=" + admin.id.String(): "Order stamps",
		"unassigned=true":                  "Hang posters",
		"person_id=" + alex.Id.String():    "Call Alex back",
		"due=overdue":                      "Call Alex back",
		"due=today":                        "Order stamps",
		"mine=true&limit=1":                "Call Alex back, Print flyers",
		"limit=1":                          "Call Alex back, Order stamps, Hang posters, Print flyers",
	} {
		q, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		if got := titles(listTasks(t, api, staff, tenant, q)); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
	for _, query := range []string{"status=done&due=overdue", "mine=true&assignee_id=" + admin.id.String(), "mine=true&unassigned=true", "limit=0", "limit=101", "due=soon"} {
		if rec := call(t, api, staff, http.MethodGet, tasksPath(tenant)+"?"+query, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", query, rec.Code)
		}
	}
	requireError(t, call(t, api, staff, http.MethodGet, tasksPath(tenant)+"?cursor=bm90LWEtdGFzaw", nil), http.StatusBadRequest, apierror.InvalidCursor)

	// Today counts the caller's own.
	if got := taskCounts(getToday(t, api, staff, tenant)); got[oapi.MyTasksOverdue] != 1 || got[oapi.MyTasksDueToday] != 0 {
		t.Errorf("staff's Today = %+v", got)
	}
	if got := taskCounts(getToday(t, api, admin, tenant)); got[oapi.MyTasksOverdue] != 0 || got[oapi.MyTasksDueToday] != 1 {
		t.Errorf("admin's Today = %+v", got)
	}

	// Done, by whoever marks it, and open again.
	done := changeTask(t, api, admin, tenant, callBack.Id, map[string]any{"done": true})
	if !done.Done || done.DoneAt == nil || done.DoneBy == nil || done.DoneBy.Id != admin.id || done.Overdue || done.Assignee.Id != staff.id {
		t.Errorf("done = %+v", done)
	}
	if again := changeTask(t, api, staff, tenant, callBack.Id, map[string]any{"done": true, "title": "Called Alex back"}); !again.DoneAt.Equal(*done.DoneAt) || again.DoneBy.Id != admin.id {
		t.Errorf("marking done twice moved who and when: %+v", again)
	}
	if got := titles(listTasks(t, api, staff, tenant, url.Values{"status": {"done"}})); got != "Called Alex back" {
		t.Errorf("done tasks = %s", got)
	}
	if got := titles(listTasks(t, api, staff, tenant, url.Values{"mine": {"true"}})); got != "Print flyers" {
		t.Errorf("open after done = %s", got)
	}
	if got := taskCounts(getToday(t, api, staff, tenant)); got[oapi.MyTasksOverdue] != 0 {
		t.Errorf("a done task still counts: %+v", got)
	}
	reopened := changeTask(t, api, staff, tenant, callBack.Id, map[string]any{"done": false})
	if reopened.Done || reopened.DoneAt != nil || reopened.DoneBy != nil || !reopened.Overdue {
		t.Errorf("opened again = %+v", reopened)
	}

	// Changes, and what is refused.
	moved := changeTask(t, api, staff, tenant, callBack.Id, map[string]any{"due_on": "2030-06-20", "clear": []string{"person_id"}})
	if moved.Overdue || moved.Person != nil || moved.DueOn.String() != "2030-06-20" || moved.Title != "Called Alex back" {
		t.Errorf("changed = %+v", moved)
	}
	requireActivityField(t, call(t, api, staff, http.MethodPatch, taskPath(tenant, callBack.Id),
		map[string]any{"due_on": "2030-06-21", "clear": []string{"due_on"}}), "clear")
	requireActivityField(t, call(t, api, staff, http.MethodPatch, taskPath(tenant, callBack.Id), map[string]any{"assignee_id": volunteer.id}), "assignee_id")
	requireActivityField(t, call(t, api, staff, http.MethodPatch, taskPath(tenant, callBack.Id), map[string]any{"title": ""}), "title")
	requireError(t, call(t, api, volunteer, http.MethodPatch, taskPath(tenant, callBack.Id), map[string]any{"done": true}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodGet, taskPath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
	rec := call(t, api, staff, http.MethodGet, taskPath(tenant, callBack.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Task](t, rec); got.Id != callBack.Id || got.Title != "Called Alex back" {
		t.Errorf("read = %+v", got)
	}

	// Deleting, audited by id only.
	requireStatus(t, call(t, api, staff, http.MethodDelete, taskPath(tenant, flyers.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodDelete, taskPath(tenant, flyers.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPatch, taskPath(tenant, flyers.Id), map[string]any{"done": true}), http.StatusNotFound, apierror.NotFound)
	rec = call(t, api, owner, http.MethodGet, "/v1/tenants/"+tenant.String()+"/audit-events?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"task.deleted"`) || strings.Contains(rec.Body.String(), "flyers") {
		t.Error("the deletion is not in the audit log, or the log holds the task's title")
	}

	// Another tenant sees none of it.
	other := newTeam(t, api)
	requireError(t, call(t, api, other.people["staff"], http.MethodGet, taskPath(tenant, stamps.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["staff"], http.MethodPatch, taskPath(other.tenant.Id, stamps.Id), map[string]any{"done": true}), http.StatusNotFound, apierror.NotFound)
	if got := listTasks(t, api, other.people["staff"], other.tenant.Id, url.Values{}); len(got) != 0 {
		t.Errorf("another tenant's tasks = %s", titles(got))
	}
	requireActivityField(t, call(t, api, staff, http.MethodPost, tasksPath(tenant), map[string]any{"title": "x", "assignee_id": other.people["staff"].id}), "assignee_id")

	// A member who is removed is taken off their open tasks.
	requireStatus(t, call(t, api, owner, http.MethodDelete, memberPath(tenant, tm.ids["admin"]), nil), http.StatusNoContent)
	if got := titles(listTasks(t, api, staff, tenant, url.Values{"unassigned": {"true"}})); got != "Order stamps, Hang posters" {
		t.Errorf("unassigned after the admin left = %s", got)
	}
}

func TestTasksFollowTheirPerson(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example"})
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Sample"})
	task := addTask(t, api, staff, tenant, map[string]any{"title": "Send the form", "person_id": dup.Id})

	// Merging moves the duplicate's tasks to the record kept.
	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)
	if got := listTasks(t, api, staff, tenant, url.Values{"person_id": {alex.Id.String()}}); len(got) != 1 || got[0].Id != task.Id || got[0].Person.LastName != "Example" {
		t.Errorf("after the merge = %+v", got)
	}

	// A deleted person's task stays, without their name.
	requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNoContent)
	rec := call(t, api, staff, http.MethodGet, taskPath(tenant, task.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Task](t, rec); got.Person == nil || !got.Person.Deleted || got.Person.FirstName != "" || got.Person.Id != alex.Id {
		t.Errorf("about a deleted person = %+v", got.Person)
	}
	requireActivityField(t, call(t, api, staff, http.MethodPost, tasksPath(tenant), map[string]any{"title": "x", "person_id": alex.Id}), "person_id")
}
