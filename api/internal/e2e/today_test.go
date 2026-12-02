package e2e

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func getToday(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) oapi.Today {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, "/v1/tenants/"+tenantID.String()+"/today", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Today](t, rec)
}

func taskCounts(today oapi.Today) map[oapi.TodayTaskKind]int64 {
	out := map[oapi.TodayTaskKind]int64{}
	for _, task := range today.Tasks {
		out[task.Kind] = task.Count
	}
	return out
}

func TestToday(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)

	// A new office has nothing to do.
	empty := getToday(t, api, staff, tenant)
	if len(empty.Tasks) != 0 || empty.Cases == nil || empty.Cases.PeriodDays != 7 || empty.Cases.Opened.ThisPeriod != 0 {
		t.Errorf("empty Today = %+v", empty)
	}

	// Staff: two overdue, one quiet. Admin: one overdue. One unassigned.
	for range 2 {
		openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Overdue", "assignee_id": staff.id, "due_on": yesterday})
	}
	quiet := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Quiet", "assignee_id": staff.id})
	inTenantAs(t, tenant, staff, "UPDATE cases SET last_activity_at = now() - interval '20 days' WHERE id = $1", quiet.Id)
	openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Admin's", "assignee_id": admin.id, "due_on": yesterday})
	openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Nobody's"})
	// Opened ten days ago and closed today; and opened ten days ago, still open.
	old := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Old", "assignee_id": admin.id})
	changeCase(t, api, admin, tenant, old.Id, map[string]any{"status": "closed"})
	older := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Older", "assignee_id": admin.id})
	for _, id := range []uuid.UUID{old.Id, older.Id} {
		inTenantAs(t, tenant, staff, "UPDATE cases SET created_at = now() - interval '10 days' WHERE id = $1", id)
	}
	// A deleted case counts for nothing.
	gone := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Gone", "due_on": yesterday})
	requireStatus(t, call(t, api, admin, http.MethodDelete, casePath(tenant, gone.Id), nil), http.StatusNoContent)

	mine := getToday(t, api, staff, tenant)
	got := taskCounts(mine)
	if got[oapi.MyCasesOverdue] != 2 || got[oapi.MyCasesQuiet] != 1 || got[oapi.UnassignedCases] != 1 || len(mine.Tasks) != 3 {
		t.Errorf("staff's tasks = %+v", mine.Tasks)
	}
	if mine.Tasks[0].Kind != oapi.MyCasesOverdue || mine.Tasks[2].Kind != oapi.UnassignedCases {
		t.Errorf("tasks are not most pressing first: %+v", mine.Tasks)
	}
	c := mine.Cases
	if c == nil || c.Opened.ThisPeriod != 5 || c.Opened.LastPeriod != 2 || c.Closed.ThisPeriod != 1 || c.Closed.LastPeriod != 0 {
		t.Errorf("figures = %+v", c)
	}

	if got := taskCounts(getToday(t, api, admin, tenant)); got[oapi.MyCasesOverdue] != 1 || got[oapi.MyCasesQuiet] != 0 || got[oapi.UnassignedCases] != 1 {
		t.Errorf("admin's tasks = %+v", got)
	}

	// A volunteer sees no tasks and no figures; a stranger, nothing.
	v := getToday(t, api, tm.people["volunteer"], tenant)
	if len(v.Tasks) != 0 || v.Cases != nil {
		t.Errorf("volunteer's Today = %+v", v)
	}
	requireError(t, call(t, api, newPerson(t, api), http.MethodGet, "/v1/tenants/"+tenant.String()+"/today", nil),
		http.StatusNotFound, apierror.NotFound)
}
