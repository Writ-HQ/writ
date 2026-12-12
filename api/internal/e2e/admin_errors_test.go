package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

const testErrorReportKey = "e2e-error-report-key-long-enough-0123456789"

// sendErrorReport posts the web app's report with key, as its server does.
func sendErrorReport(t *testing.T, api http.Handler, key string, report any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/error-reports", bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-tenants")
	if key != "" {
		req.Header.Set("Writ-Error-Report-Key", key)
	}
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func adminErrors(t *testing.T, api *testAPI, as person, q url.Values) oapi.AdminErrorPage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, "/v1/admin/errors?"+q.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AdminErrorPage](t, rec)
}

func findError(page oapi.AdminErrorPage, typ string) *oapi.AdminError {
	for _, e := range page.Data {
		if e.Type == typ {
			return &e
		}
	}
	return nil
}

func TestAdminErrors(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Food Bank "+uuid.NewString()[:8], oapi.TenantKindCharity)
	admin := newPlatformAdmin(t, api)
	staff := tm.people["staff"]

	// An error behind a 500 in the workspace, as the API's store records it.
	apiType := "*e2e.Error" + uuid.NewString()[:8]
	if _, err := errtrack.Record(t.Context(), db.App, errtrack.Occurrence{
		Service: errtrack.ServiceAPI,
		Captured: errreport.Captured{Level: errreport.LevelError, Type: apiType, Summary: "SQLSTATE 23505", Frames: []errreport.Frame{
			{Function: "github.com/Writ-HQ/writ/api/internal/contacts.(*Service).Create", File: "service.go", Line: 80, InApp: true},
		}},
		Route: "POST /v1/tenants/{tenant_id}/people", Release: "abc123", Environment: "test", RequestID: "req-e2e", Status: 500,
		TenantID: tm.tenant.Id, UserID: staff.id,
	}); err != nil {
		t.Fatal(err)
	}
	webType := "TypeError" + uuid.NewString()[:8]
	webReport := map[string]any{
		"type": webType, "kind": "render", "route": "/[locale]/app/contacts", "release": "web-1",
		"frames": []map[string]any{{"function": "ContactsPage", "file": "app/[locale]/app/contacts/page.tsx", "line": 12, "in_app": true}},
	}

	t.Run("the web app's server reports with the key, and nobody else", func(t *testing.T) {
		for _, key := range []string{"", "wrong-key-wrong-key-wrong-key-wrong-key"} {
			requireError(t, sendErrorReport(t, api, key, webReport), http.StatusNotFound, apierror.NotFound)
		}
		bad := map[string]any{"type": "", "kind": "browser", "route": "/"}
		requireStatus(t, sendErrorReport(t, api, testErrorReportKey, bad), http.StatusUnprocessableEntity)
		requireStatus(t, sendErrorReport(t, api, testErrorReportKey, webReport), http.StatusNoContent)
	})

	t.Run("only platform administrators", func(t *testing.T) {
		as := tm.people["owner"]
		if as.id == admin.id {
			t.Fatal("the owner is the administrator")
		}
		for _, p := range []struct{ method, path string }{
			{http.MethodGet, "/v1/admin/errors"},
			{http.MethodGet, "/v1/admin/errors/" + uuid.NewString()},
			{http.MethodPost, "/v1/admin/errors/" + uuid.NewString() + "/resolve"},
		} {
			requireError(t, call(t, api, tm.people["admin"], p.method, p.path, nil), http.StatusForbidden, apierror.PermissionDenied)
		}
	})

	var apiError, webError oapi.AdminError
	t.Run("the list filters by program and status", func(t *testing.T) {
		page := adminErrors(t, api, admin, url.Values{"service": {"api"}, "limit": {"100"}})
		e := findError(page, apiType)
		if e == nil {
			t.Fatal("the API's error is not listed")
		}
		apiError = *e
		if e.Service != oapi.AdminErrorServiceApi || e.Status != oapi.AdminErrorStatusOpen || e.Occurrences != 1 || e.LastDay != 1 ||
			e.Summary != "SQLSTATE 23505" || e.Route != "POST /v1/tenants/{tenant_id}/people" {
			t.Errorf("error = %+v", e)
		}
		if findError(page, webType) != nil {
			t.Error("the web app's error is listed as the API's")
		}
		e = findError(adminErrors(t, api, admin, url.Values{"service": {"web"}, "limit": {"100"}}), webType)
		if e == nil {
			t.Fatal("the web app's error is not listed")
		}
		webError = *e
		if e.Summary != "render" || e.Level != oapi.AdminErrorLevelError {
			t.Errorf("web error = %+v", e)
		}
		if findError(adminErrors(t, api, admin, url.Values{"status": {"resolved"}, "limit": {"100"}}), apiType) != nil {
			t.Error("an open error is listed as resolved")
		}
		requireStatus(t, call(t, api, admin, http.MethodGet, "/v1/admin/errors?status=gone", nil), http.StatusBadRequest)
	})

	t.Run("the list pages", func(t *testing.T) {
		first := adminErrors(t, api, admin, url.Values{"limit": {"1"}})
		if len(first.Data) != 1 || first.Page.NextCursor == nil {
			t.Fatalf("first page = %+v", first)
		}
		second := adminErrors(t, api, admin, url.Values{"limit": {"1"}, "cursor": {*first.Page.NextCursor}})
		if len(second.Data) != 1 || second.Data[0].Id == first.Data[0].Id {
			t.Errorf("second page = %+v", second)
		}
		requireStatus(t, call(t, api, admin, http.MethodGet, "/v1/admin/errors?cursor=nope", nil), http.StatusBadRequest)
	})

	t.Run("an error's page names the workspace and account", func(t *testing.T) {
		rec := call(t, api, admin, http.MethodGet, "/v1/admin/errors/"+apiError.Id.String(), nil)
		requireStatus(t, rec, http.StatusOK)
		d := decode[oapi.AdminErrorDetail](t, rec)
		if d.Error.Id != apiError.Id || len(d.Events) != 1 {
			t.Fatalf("detail = %+v", d)
		}
		ev := d.Events[0]
		if ev.Workspace == nil || ev.Workspace.Id != tm.tenant.Id || ev.Workspace.Name != tm.tenant.Name {
			t.Errorf("workspace = %+v", ev.Workspace)
		}
		if ev.Account == nil || ev.Account.Id != staff.id {
			t.Errorf("account = %+v", ev.Account)
		}
		if ev.StatusCode == nil || *ev.StatusCode != 500 || ev.RequestId != "req-e2e" || ev.Release != "abc123" ||
			len(ev.Frames) != 1 || ev.Frames[0].Line != 80 {
			t.Errorf("occurrence = %+v", ev)
		}

		rec = call(t, api, admin, http.MethodGet, "/v1/admin/errors/"+webError.Id.String(), nil)
		requireStatus(t, rec, http.StatusOK)
		if ev := decode[oapi.AdminErrorDetail](t, rec).Events[0]; ev.Workspace != nil || ev.Account != nil || ev.Release != "web-1" {
			t.Errorf("web occurrence = %+v", ev)
		}
		requireError(t, call(t, api, admin, http.MethodGet, "/v1/admin/errors/"+uuid.NewString(), nil), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("the overview counts errors", func(t *testing.T) {
		rec := call(t, api, admin, http.MethodGet, "/v1/admin/overview", nil)
		requireStatus(t, rec, http.StatusOK)
		if c := decode[oapi.AdminOverview](t, rec).Errors; c.NewToday < 2 || c.Open < 2 {
			t.Errorf("counts = %+v, want at least these two", c)
		}
	})

	t.Run("resolving, ignoring and reopening are recorded", func(t *testing.T) {
		path := "/v1/admin/errors/" + apiError.Id.String()
		status := func() oapi.AdminErrorStatus {
			rec := call(t, api, admin, http.MethodGet, path, nil)
			requireStatus(t, rec, http.StatusOK)
			return decode[oapi.AdminErrorDetail](t, rec).Error.Status
		}
		requireStatus(t, call(t, api, admin, http.MethodPost, path+"/resolve", nil), http.StatusNoContent)
		if got := status(); got != oapi.AdminErrorStatusResolved {
			t.Errorf("status = %s, want resolved", got)
		}
		// Again changes nothing and records nothing.
		requireStatus(t, call(t, api, admin, http.MethodPost, path+"/resolve", nil), http.StatusNoContent)
		requireStatus(t, call(t, api, admin, http.MethodPost, path+"/ignore", nil), http.StatusNoContent)
		requireStatus(t, call(t, api, admin, http.MethodPost, path+"/reopen", nil), http.StatusNoContent)
		if got := status(); got != oapi.AdminErrorStatusOpen {
			t.Errorf("status = %s, want open", got)
		}
		requireError(t, call(t, api, admin, http.MethodPost, "/v1/admin/errors/"+uuid.NewString()+"/resolve", nil), http.StatusNotFound, apierror.NotFound)

		rec := call(t, api, admin, http.MethodGet, "/v1/admin/activity?limit=20", nil)
		requireStatus(t, rec, http.StatusOK)
		seen := map[string]int{}
		for _, a := range decode[oapi.AdminActivityPage](t, rec).Data {
			if a.TargetType != oapi.AdminActivityTargetTypeError || a.TargetId == nil || *a.TargetId != apiError.Id {
				continue
			}
			seen[a.Action]++
			if a.Actor.Id != admin.id || a.Metadata["from"] == nil || a.Metadata["type"] != apiType {
				t.Errorf("activity = %+v", a)
			}
		}
		if seen["error.resolved"] != 1 || seen["error.ignored"] != 1 || seen["error.reopened"] != 1 {
			t.Errorf("recorded %v, want each once", seen)
		}
	})
}

// mentions returns the emails sent to address that name errType.
func mentions(box *outbox, address, errType string) int {
	n := 0
	for _, e := range box.to(address) {
		if strings.Contains(e.Text, errType) {
			n++
		}
	}
	return n
}

func TestErrorAlerts(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	address := "alerts-" + uuid.NewString()[:8] + "@example.test"
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE users SET email = $1 WHERE id = $2", address, admin.id); err != nil {
		t.Fatal(err)
	}
	errType := "*e2e.AlertError" + uuid.NewString()[:8]
	record := func() uuid.UUID {
		t.Helper()
		id, err := errtrack.Record(t.Context(), db.App, errtrack.Occurrence{
			Service:  errtrack.ServiceWorker,
			Captured: errreport.Captured{Level: errreport.LevelError, Type: errType},
			JobKind:  "export.write",
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	run := func(box *outbox) error {
		w := &messaging.ErrorAlertWorker{DB: db.App, Mailer: box.mailer()}
		return w.Work(t.Context(), &river.Job[messaging.ErrorAlertArgs]{})
	}

	id := record()
	t.Run("a failed send leaves the error to tell", func(t *testing.T) {
		w := &messaging.ErrorAlertWorker{DB: db.App, Mailer: messaging.Mailer{Sender: refusingSender{}, From: "mail@example.test", WebURL: "https://app.example.test"}}
		if err := w.Work(t.Context(), &river.Job[messaging.ErrorAlertArgs]{}); err == nil {
			t.Error("a run that sent nothing succeeded")
		}
	})

	box := &outbox{}
	t.Run("a new error is told once, with a link and nothing private", func(t *testing.T) {
		if err := run(box); err != nil {
			t.Fatal(err)
		}
		if n := mentions(box, address, errType); n != 1 {
			t.Fatalf("%d emails name the error, want 1", n)
		}
		e := box.to(address)[0]
		for _, want := range []string{"New: " + errType, "Nouvelle : " + errType, "background worker, export.write", "https://app.example.test/en/app/admin/errors/" + id.String()} {
			if !strings.Contains(e.Text, want) {
				t.Errorf("the alert does not say %q:\n%s", want, e.Text)
			}
		}
		record()
		if err := run(box); err != nil {
			t.Fatal(err)
		}
		if n := mentions(box, address, errType); n != 1 {
			t.Errorf("%d emails name the error after it happened again while open, want 1", n)
		}
	})

	t.Run("a resolved error is told again when it comes back", func(t *testing.T) {
		requireStatus(t, call(t, api, admin, http.MethodPost, "/v1/admin/errors/"+id.String()+"/resolve", nil), http.StatusNoContent)
		record()
		if err := run(box); err != nil {
			t.Fatal(err)
		}
		if n := mentions(box, address, "Back: "+errType); n != 1 {
			t.Errorf("%d emails say the error is back, want 1", n)
		}
	})
}
