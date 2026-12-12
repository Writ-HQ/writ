package e2e

import (
	"net/http"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// findActivity pages through the admin log, newest first, for the first
// action by actor named action. Other tests' administrators write to the
// same log, so it looks a few pages deep.
func findActivity(t *testing.T, api *testAPI, admin person, action string) (oapi.AdminActivity, bool) {
	t.Helper()
	path := "/v1/admin/activity?limit=100"
	for range 10 {
		rec := call(t, api, admin, http.MethodGet, path, nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.AdminActivityPage](t, rec)
		for _, a := range page.Data {
			if a.Actor.Id == admin.id && a.Action == action {
				return a, true
			}
		}
		if page.Page.NextCursor == nil {
			break
		}
		path = "/v1/admin/activity?limit=100&cursor=" + *page.Page.NextCursor
	}
	return oapi.AdminActivity{}, false
}

func TestAdminPanel(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Charity", oapi.TenantKindCharity)
	admin := newPlatformAdmin(t, api)
	email := uniqueEmail("panel")
	target := newPersonWithEmail(t, api, email)

	t.Run("only platform administrators", func(t *testing.T) {
		for _, path := range []string{"/v1/admin/overview", "/v1/admin/activity"} {
			requireError(t, call(t, api, tm.people["admin"], http.MethodGet, path, nil), http.StatusForbidden, apierror.PermissionDenied)
		}
	})

	t.Run("the overview counts workspaces and accounts", func(t *testing.T) {
		rec := call(t, api, admin, http.MethodGet, "/v1/admin/overview", nil)
		requireStatus(t, rec, http.StatusOK)
		o := decode[oapi.AdminOverview](t, rec)
		if o.Workspaces.Total < 1 || o.Workspaces.CreatedThisWeek < 1 || o.Accounts.Total < 2 || o.Accounts.PlatformAdmins < 1 || o.Accounts.CreatedThisWeek < 2 {
			t.Errorf("overview = %+v", o)
		}
		var kinds, statuses int64
		charity := false
		for _, k := range o.Workspaces.ByKind {
			kinds += k.Count
			charity = charity || k.Kind == oapi.TenantKindCharity
		}
		for _, s := range o.Workspaces.ByBillingStatus {
			statuses += s.Count
		}
		if kinds != o.Workspaces.Total || statuses != o.Workspaces.Total || !charity {
			t.Errorf("by kind %d, by status %d, total %d, charity %v", kinds, statuses, o.Workspaces.Total, charity)
		}
	})

	t.Run("what administrators do is recorded, with who and why", func(t *testing.T) {
		requireStatus(t, call(t, api, admin, http.MethodPost, "/v1/admin/accounts/lock", lockBody(email, "Ticket 2001")), http.StatusOK)
		requireStatus(t, call(t, api, admin, http.MethodPost, "/v1/admin/accounts/unlock", lockBody(email, "Ticket 2002")), http.StatusOK)
		later := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
		setBilling(t, api, admin, tm.tenant.Id, "trial", &later)

		locked, ok := findActivity(t, api, admin, "account.locked")
		if !ok {
			t.Fatal("no account.locked entry")
		}
		if locked.TargetType != oapi.AdminActivityTargetTypeUser || locked.TargetId == nil || *locked.TargetId != target.id || locked.TargetUser == nil ||
			locked.TargetUser.Email != email || locked.Reason == nil || *locked.Reason != "Ticket 2001" {
			t.Errorf("account.locked = %+v", locked)
		}
		if _, ok := findActivity(t, api, admin, "account.unlocked"); !ok {
			t.Error("no account.unlocked entry")
		}
		billing, ok := findActivity(t, api, admin, "workspace.billing_set")
		if !ok {
			t.Fatal("no workspace.billing_set entry")
		}
		if billing.Workspace == nil || billing.Workspace.Id != tm.tenant.Id || billing.Workspace.Name != "Example Charity" ||
			billing.Metadata["status"] != "trial" || billing.Reason == nil {
			t.Errorf("workspace.billing_set = %+v", billing)
		}
	})

	t.Run("a bad cursor or limit is refused", func(t *testing.T) {
		requireError(t, call(t, api, admin, http.MethodGet, "/v1/admin/activity?cursor=nope", nil), http.StatusBadRequest, apierror.InvalidCursor)
		requireStatus(t, call(t, api, admin, http.MethodGet, "/v1/admin/activity?limit=0", nil), http.StatusBadRequest)
	})

	t.Run("a locked administrator is shut out", func(t *testing.T) {
		otherEmail := uniqueEmail("admin")
		other := makePlatformAdmin(t, newPersonWithEmail(t, api, otherEmail))
		requireStatus(t, call(t, api, admin, http.MethodPost, "/v1/admin/accounts/lock", lockBody(otherEmail, "Ticket 2003")), http.StatusOK)
		requireStatus(t, call(t, api, other, http.MethodGet, "/v1/admin/overview", nil), http.StatusUnauthorized)
	})
}
