package e2e

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func adminAccountPath(id uuid.UUID) string { return "/v1/admin/accounts/" + id.String() }

func listAdminAccounts(t *testing.T, api *testAPI, as person, q url.Values) oapi.AdminAccountPage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, "/v1/admin/accounts?"+q.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AdminAccountPage](t, rec)
}

func searchAdminAccounts(t *testing.T, api *testAPI, as person, body map[string]any) oapi.AdminAccountPage {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, "/v1/admin/accounts/search", body)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AdminAccountPage](t, rec)
}

func getAdminAccount(t *testing.T, api *testAPI, as person, id uuid.UUID) oapi.AdminAccountDetail {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, adminAccountPath(id), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AdminAccountDetail](t, rec)
}

func (a *testAPI) closedCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.closed)
}

func TestAdminAccounts(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Food Bank "+uuid.NewString()[:8], oapi.TenantKindCharity)
	id := tm.tenant.Id
	admin := newPlatformAdmin(t, api)
	email := uniqueEmail("accounts")
	loner := newPersonWithEmail(t, api, email)
	staff := tm.people["staff"]

	t.Run("only platform administrators", func(t *testing.T) {
		as := tm.people["admin"]
		requireError(t, call(t, api, as, http.MethodGet, "/v1/admin/accounts", nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, as, http.MethodGet, adminAccountPath(loner.id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, as, http.MethodPost, adminAccountPath(loner.id)+"/access-report", nil), http.StatusForbidden, apierror.PermissionDenied)
		for _, change := range []string{"/lock", "/unlock", "/close"} {
			requireError(t, call(t, api, as, http.MethodPost, adminAccountPath(loner.id)+change, suspensionBody(as, "Ticket 4000")),
				http.StatusForbidden, apierror.PermissionDenied)
		}
	})

	t.Run("the list searches and filters", func(t *testing.T) {
		page := searchAdminAccounts(t, api, admin, map[string]any{"query": email})
		if len(page.Data) != 1 || page.Data[0].Id != loner.id || page.Data[0].Email != email || page.Data[0].Status != oapi.AdminAccountStatusActive {
			t.Fatalf("search = %+v", page.Data)
		}
		if page.Data[0].Workspaces != 0 || page.Data[0].PlatformAdmin {
			t.Errorf("account = %+v", page.Data[0])
		}
		if got := searchAdminAccounts(t, api, admin, map[string]any{"query": email, "no_workspace": false}); len(got.Data) != 0 {
			t.Errorf("the on-a-workspace filter found %+v", got.Data)
		}
		if got := searchAdminAccounts(t, api, admin, map[string]any{"query": email, "platform_admin": true}); len(got.Data) != 0 {
			t.Errorf("the administrator filter found %+v", got.Data)
		}
		first := listAdminAccounts(t, api, admin, url.Values{"limit": {"1"}})
		if len(first.Data) != 1 || first.Page.NextCursor == nil {
			t.Fatalf("first page = %+v", first)
		}
		second := listAdminAccounts(t, api, admin, url.Values{"limit": {"1"}, "cursor": {*first.Page.NextCursor}})
		if len(second.Data) != 1 || second.Data[0].Id == first.Data[0].Id {
			t.Errorf("second page = %+v", second.Data)
		}
		requireError(t, call(t, api, admin, http.MethodGet, "/v1/admin/accounts?status=gone", nil), http.StatusBadRequest, apierror.BadRequest)
		requireError(t, call(t, api, admin, http.MethodPost, "/v1/admin/accounts/search", map[string]any{"query": " "}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireError(t, call(t, api, tm.people["admin"], http.MethodPost, "/v1/admin/accounts/search", map[string]any{"query": email}),
			http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("an account's page has its workspaces and events", func(t *testing.T) {
		d := getAdminAccount(t, api, admin, tm.people["owner"].id)
		if len(d.Workspaces) != 1 || d.Workspaces[0].Workspace.Id != id || d.Workspaces[0].Role != oapi.RoleOwner || !d.Workspaces[0].SoleOwner {
			t.Fatalf("workspaces = %+v", d.Workspaces)
		}
		if d.Account.Workspaces != 1 {
			t.Errorf("account = %+v", d.Account)
		}
		found := false
		for _, e := range d.Events {
			found = found || e.Type == "user.provisioned"
		}
		if !found {
			t.Errorf("events = %+v", d.Events)
		}
		requireError(t, call(t, api, admin, http.MethodGet, adminAccountPath(uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("locking asks for a reason and a confirmation", func(t *testing.T) {
		path := adminAccountPath(loner.id) + "/lock"
		requireError(t, call(t, api, admin, http.MethodPost, path, suspensionBody(admin, " ")), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		// Locking keeps reasons of at most 200 characters, as by address.
		requireError(t, call(t, api, admin, http.MethodPost, path, suspensionBody(admin, strings.Repeat("x", 201))),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireError(t, call(t, api, admin, http.MethodPost, path, map[string]any{"reason": "Ticket 4001", "confirmation": "stale"}),
			http.StatusBadRequest, apierror.SignInExpired)
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(uuid.New())+"/lock", suspensionBody(admin, "Ticket 4001")),
			http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(admin.id)+"/lock", suspensionBody(admin, "Ticket 4001")),
			http.StatusConflict, apierror.Conflict)
		requireStatus(t, getMe(t, api, loner.token), http.StatusOK)
	})

	t.Run("a locked account is refused until unlocked", func(t *testing.T) {
		path := adminAccountPath(loner.id)
		requireStatus(t, call(t, api, admin, http.MethodPost, path+"/lock", suspensionBody(admin, "Ticket 4002")), http.StatusNoContent)
		if rec := getMe(t, api, loner.token); rec.Code != http.StatusUnauthorized || decode[oapi.Error](t, rec).Code != apierror.AccountDisabled {
			t.Fatalf("GET /v1/me when locked = %d", rec.Code)
		}
		if a, ok := findActivity(t, api, admin, "account.locked"); !ok || a.TargetId == nil || *a.TargetId != loner.id || a.Reason == nil || *a.Reason != "Ticket 4002" {
			t.Errorf("activity = %+v, %v", a, ok)
		}
		if got := searchAdminAccounts(t, api, admin, map[string]any{"query": email, "status": "locked"}); len(got.Data) != 1 || got.Data[0].LockedAt == nil {
			t.Errorf("the locked filter found %+v", got.Data)
		}
		requireStatus(t, call(t, api, admin, http.MethodPost, path+"/unlock", suspensionBody(admin, "Ticket 4003")), http.StatusNoContent)
		requireStatus(t, getMe(t, api, loner.token), http.StatusOK)
	})

	t.Run("an access report is recorded before it is read", func(t *testing.T) {
		rec := call(t, api, admin, http.MethodPost, adminAccountPath(loner.id)+"/access-report", nil)
		requireStatus(t, rec, http.StatusOK)
		r := decode[oapi.AdminAccountReport](t, rec)
		if r.Account.Id != loner.id || r.Account.Email != email || len(r.Workspaces) != 0 {
			t.Fatalf("report = %+v", r)
		}
		locks := 0
		for _, e := range r.Events {
			if e.Type == "account.disabled" {
				locks++
				if e.Details["reason"] != "Ticket 4002" || e.Details["by"] != admin.id.String() {
					t.Errorf("lock details = %+v", e.Details)
				}
			}
		}
		if locks != 1 {
			t.Errorf("account.disabled events = %d, want 1", locks)
		}
		if a, ok := findActivity(t, api, admin, "account.access_report"); !ok || a.TargetId == nil || *a.TargetId != loner.id {
			t.Errorf("activity = %+v, %v", a, ok)
		}
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(uuid.New())+"/access-report", nil), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("closing waits for another owner and spares administrators", func(t *testing.T) {
		owner := tm.people["owner"]
		// The owner is a platform administrator, so that is refused first.
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(owner.id)+"/close", suspensionBody(admin, "Ticket 4004")),
			http.StatusConflict, apierror.Conflict)
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(admin.id)+"/close", suspensionBody(admin, "Ticket 4004")),
			http.StatusConflict, apierror.Conflict)
		// Without the rights, it is the workspace's only owner.
		err := database.WithUser(t.Context(), db.Owner, owner.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "UPDATE users SET platform_admin = false WHERE id = $1", owner.id)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(owner.id)+"/close", suspensionBody(admin, "Ticket 4004")),
			http.StatusConflict, apierror.LastOwner)
		if got := getAdminAccount(t, api, admin, owner.id); got.Account.Status != oapi.AdminAccountStatusActive || len(got.Workspaces) != 1 {
			t.Errorf("after refusals: %+v", got)
		}
		if api.closedCount() != 0 {
			t.Errorf("closed at the provider %d times", api.closedCount())
		}
	})

	t.Run("closing takes the account off its workspaces and blanks it", func(t *testing.T) {
		before := api.closedCount()
		api.mu.Lock()
		api.providerDown = true
		api.mu.Unlock()
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(staff.id)+"/close", suspensionBody(admin, "Ticket 4005")),
			http.StatusServiceUnavailable, apierror.ServiceUnavailable)
		// Taken off the workspace already, but still open: closing again
		// finishes.
		if got := getAdminAccount(t, api, admin, staff.id); got.Account.Status != oapi.AdminAccountStatusActive || len(got.Workspaces) != 0 {
			t.Fatalf("after the provider failed: %+v", got)
		}
		api.mu.Lock()
		api.providerDown = false
		api.mu.Unlock()
		requireStatus(t, call(t, api, admin, http.MethodPost, adminAccountPath(staff.id)+"/close", suspensionBody(admin, "Ticket 4005")),
			http.StatusNoContent)
		if api.closedCount() != before+1 {
			t.Errorf("closed at the provider %d times, want 1", api.closedCount()-before)
		}

		got := getAdminAccount(t, api, admin, staff.id)
		if got.Account.Status != oapi.AdminAccountStatusClosed || got.Account.ClosedAt == nil || got.Account.LockedAt == nil ||
			got.Account.DisplayName != "" || got.Account.Email != "" {
			t.Errorf("closed account = %+v", got.Account)
		}
		if rec := getMe(t, api, staff.token); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET /v1/me when closed = %d", rec.Code)
		}
		for _, m := range listMembers(t, api, id, tm.people["owner"], "").Data {
			if m.UserId == staff.id {
				t.Errorf("still on the team: %+v", m)
			}
		}
		removed := auditEventsOf(t, api, tm.people["owner"], id, "member.removed")
		if len(removed) != 1 || removed[0].Metadata["account_closed"] != true {
			t.Errorf("member.removed = %+v", removed)
		}
		if a, ok := findActivity(t, api, admin, "account.closed"); !ok || a.TargetId == nil || *a.TargetId != staff.id || a.Reason == nil || *a.Reason != "Ticket 4005" {
			t.Errorf("activity = %+v, %v", a, ok)
		}
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(staff.id)+"/close", suspensionBody(admin, "Ticket 4006")),
			http.StatusConflict, apierror.AccountClosed)
		requireError(t, call(t, api, admin, http.MethodPost, adminAccountPath(staff.id)+"/unlock", suspensionBody(admin, "Ticket 4006")),
			http.StatusConflict, apierror.AccountClosed)
		if page := listAdminAccounts(t, api, admin, url.Values{"status": {"closed"}, "limit": {"100"}}); len(page.Data) == 0 {
			t.Error("the closed filter found nothing")
		}
	})
}
