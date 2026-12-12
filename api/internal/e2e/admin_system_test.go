package e2e

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func adminJobPath(id int64, action string) string {
	return "/v1/admin/jobs/" + strconv.FormatInt(id, 10) + "/" + action
}

func listAdminJobs(t *testing.T, api *testAPI, as person, q url.Values) oapi.AdminJobPage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, "/v1/admin/jobs?"+q.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AdminJobPage](t, rec)
}

func jobState(t *testing.T, id int64) string {
	t.Helper()
	var state string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT state::text FROM river.river_job WHERE id = $1", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestAdminSystem(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Food Bank "+uuid.NewString()[:8], oapi.TenantKindCharity)
	admin := newPlatformAdmin(t, api)

	// A job that gave up, for the workspace, with something private in
	// its arguments that must never be shown.
	kind := "e2e_system_" + uuid.NewString()[:8]
	var jobID int64
	if err := db.Superuser.QueryRow(t.Context(),
		`INSERT INTO river.river_job (args, kind, max_attempts, state, attempt, finalized_at, errors)
		VALUES (jsonb_build_object('tenant_id', $1::text, 'note', 'Robin Example'), $2, 3, 'discarded', 3, now(),
			ARRAY['{"at":"2026-12-12T00:00:00Z","attempt":3,"error":"robin@example.test refused"}'::jsonb])
		RETURNING id`, tm.tenant.Id, kind).Scan(&jobID); err != nil {
		t.Fatal(err)
	}

	t.Run("only platform administrators", func(t *testing.T) {
		as := tm.people["admin"]
		requireError(t, call(t, api, as, http.MethodGet, "/v1/admin/system", nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, as, http.MethodGet, "/v1/admin/jobs", nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, as, http.MethodPost, adminJobPath(jobID, "retry"), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, as, http.MethodPost, adminJobPath(jobID, "cancel"), nil), http.StatusForbidden, apierror.PermissionDenied)
		if got := jobState(t, jobID); got != "discarded" {
			t.Errorf("state = %s after refusals", got)
		}
	})

	t.Run("the system health counts and words", func(t *testing.T) {
		rec := call(t, api, admin, http.MethodGet, "/v1/admin/system", nil)
		requireStatus(t, rec, http.StatusOK)
		if body := rec.Body.String(); containsAny(body, "Robin", "robin@example.test") {
			t.Errorf("the system health shows a job's arguments or errors: %s", body)
		}
		sys := decode[oapi.AdminSystem](t, rec)
		if sys.Checks.Database != oapi.AdminSystemChecksDatabaseOk || sys.Checks.Redis != oapi.AdminSystemChecksRedisOff {
			t.Errorf("checks = %+v", sys.Checks)
		}
		if len(sys.Providers) == 0 || sys.Providers[0] != (oapi.AdminProvider{Name: oapi.AdminProviderNameFiles, Source: oapi.AdminProviderSourceApi, Mode: "folder"}) {
			t.Errorf("providers = %+v", sys.Providers)
		}
		var failed bool
		for _, k := range sys.Jobs.ByKind {
			if k.Kind == kind {
				failed = k.FailedDay == 1 && k.FailedWeek == 1 && k.Waiting == 0
			}
		}
		if !failed {
			t.Errorf("by kind = %+v, want the failed job counted", sys.Jobs.ByKind)
		}
		if len(sys.Jobs.ByState) != 8 {
			t.Errorf("by state = %+v, want every state", sys.Jobs.ByState)
		}
	})

	t.Run("the failed job is listed without its arguments", func(t *testing.T) {
		rec := call(t, api, admin, http.MethodGet, "/v1/admin/jobs?limit=100", nil)
		requireStatus(t, rec, http.StatusOK)
		if body := rec.Body.String(); containsAny(body, "Robin", "robin@example.test") {
			t.Errorf("the list shows a job's arguments or errors: %s", body)
		}
		var job *oapi.AdminJob
		for _, j := range decode[oapi.AdminJobPage](t, rec).Data {
			if j.Id == jobID {
				job = &j
			}
		}
		if job == nil {
			t.Fatal("the failed job is not listed")
		}
		if job.State != oapi.AdminJobStateFailed || job.Attempt != 3 || job.Workspace == nil || job.Workspace.Id != tm.tenant.Id || job.FinalizedAt == nil {
			t.Errorf("job = %+v", job)
		}
		if got := listAdminJobs(t, api, admin, url.Values{"state": {"waiting"}, "limit": {"100"}}); containsJob(got, jobID) {
			t.Error("the failed job is listed as waiting")
		}
		requireError(t, call(t, api, admin, http.MethodGet, "/v1/admin/jobs?state=lost", nil), http.StatusBadRequest, apierror.BadRequest)
		requireError(t, call(t, api, admin, http.MethodGet, "/v1/admin/jobs?cursor=x", nil), http.StatusBadRequest, apierror.InvalidCursor)
	})

	t.Run("retrying and cancelling, each recorded", func(t *testing.T) {
		requireError(t, call(t, api, admin, http.MethodPost, adminJobPath(jobID, "cancel"), nil), http.StatusConflict, apierror.Conflict)
		requireStatus(t, call(t, api, admin, http.MethodPost, adminJobPath(jobID, "retry"), nil), http.StatusNoContent)
		if got := jobState(t, jobID); got != "available" {
			t.Fatalf("state after retrying = %s, want available", got)
		}
		requireError(t, call(t, api, admin, http.MethodPost, adminJobPath(jobID, "retry"), nil), http.StatusConflict, apierror.Conflict)
		if !containsJob(listAdminJobs(t, api, admin, url.Values{"state": {"waiting"}, "limit": {"100"}}), jobID) {
			t.Error("the retried job is not listed as waiting")
		}
		requireStatus(t, call(t, api, admin, http.MethodPost, adminJobPath(jobID, "cancel"), nil), http.StatusNoContent)
		if got := jobState(t, jobID); got != "cancelled" {
			t.Fatalf("state after cancelling = %s, want cancelled", got)
		}
		requireError(t, call(t, api, admin, http.MethodPost, adminJobPath(1<<62, "retry"), nil), http.StatusNotFound, apierror.NotFound)

		rec := call(t, api, admin, http.MethodGet, "/v1/admin/activity?limit=10", nil)
		requireStatus(t, rec, http.StatusOK)
		want := map[string]bool{"job.retried": false, "job.cancelled": false}
		for _, a := range decode[oapi.AdminActivityPage](t, rec).Data {
			if _, ok := want[a.Action]; !ok || a.Metadata["kind"] != kind {
				continue
			}
			want[a.Action] = true
			if a.TargetType != oapi.AdminActivityTargetTypeJob || a.TargetId != nil || a.Metadata["job_id"] != float64(jobID) ||
				a.Workspace == nil || a.Workspace.Id != tm.tenant.Id || a.Actor.Id != admin.id {
				t.Errorf("activity = %+v", a)
			}
		}
		for action, seen := range want {
			if !seen {
				t.Errorf("%s is not in the activity", action)
			}
		}
	})
}

func containsAny(s string, parts ...string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func containsJob(page oapi.AdminJobPage, id int64) bool {
	for _, j := range page.Data {
		if j.Id == id {
			return true
		}
	}
	return false
}
