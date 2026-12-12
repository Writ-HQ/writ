package e2e

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// fakeConfirmer stands in for Writ's own sign-in: a platform
// administrator has confirmed who they are when the confirmation is
// "confirmed:" and their id.
type fakeConfirmer struct{}

func (fakeConfirmer) Confirmed(user auth.User, confirmation string) bool {
	return confirmation == "confirmed:"+user.ID.String()
}

func suspensionBody(as person, reason string) map[string]any {
	return map[string]any{"reason": reason, "confirmation": "confirmed:" + as.id.String()}
}

func adminWorkspacePath(id uuid.UUID) string { return "/v1/admin/workspaces/" + id.String() }

func listAdminWorkspaces(t *testing.T, api *testAPI, as person, q url.Values) oapi.AdminWorkspacePage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, "/v1/admin/workspaces?"+q.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.AdminWorkspacePage](t, rec)
}

// auditEventsOf lists the workspace's audit events with the action.
func auditEventsOf(t *testing.T, api *testAPI, as person, id uuid.UUID, action string) []oapi.AuditEvent {
	t.Helper()
	var out []oapi.AuditEvent
	for _, e := range listAudit(t, api, as, id, url.Values{"limit": {"100"}}).Data {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

func TestAdminWorkspaces(t *testing.T) {
	api := newAPI(t, auth.Options{})
	name := "Example Food Bank " + uuid.NewString()[:8]
	tm := newTeamOfKind(t, api, name, oapi.TenantKindCharity)
	id := tm.tenant.Id
	admin := newPlatformAdmin(t, api)
	staff := tm.people["staff"]
	addPerson(t, api, staff, id, map[string]any{"first_name": "Robin"})
	addPerson(t, api, staff, id, map[string]any{"first_name": "Sam"})

	t.Run("only platform administrators", func(t *testing.T) {
		as := tm.people["admin"]
		requireError(t, call(t, api, as, http.MethodGet, "/v1/admin/workspaces", nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, as, http.MethodGet, adminWorkspacePath(id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, as, http.MethodPost, adminWorkspacePath(id)+"/suspend", suspensionBody(as, "Ticket 3000")),
			http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("the list searches and filters", func(t *testing.T) {
		page := listAdminWorkspaces(t, api, admin, url.Values{"q": {name[18:]}})
		if len(page.Data) != 1 || page.Data[0].Id != id || page.Data[0].Name != name || page.Data[0].Kind != oapi.TenantKindCharity {
			t.Fatalf("search = %+v", page.Data)
		}
		if page.Data[0].Members != int64(len(tm.people)) {
			t.Errorf("members = %d, want %d", page.Data[0].Members, len(tm.people))
		}
		if got := listAdminWorkspaces(t, api, admin, url.Values{"q": {name[18:]}, "kind": {"office"}}); len(got.Data) != 0 {
			t.Errorf("an office filter found %+v", got.Data)
		}
		if got := listAdminWorkspaces(t, api, admin, url.Values{"q": {"%"}}); len(got.Data) != 0 {
			t.Errorf("a %% matched %d workspaces: it should be taken literally", len(got.Data))
		}
		newTeamOfKind(t, api, "Example Hardware "+uuid.NewString()[:8], oapi.TenantKindBusiness)
		first := listAdminWorkspaces(t, api, admin, url.Values{"limit": {"1"}})
		if len(first.Data) != 1 || first.Page.NextCursor == nil {
			t.Fatalf("first page = %+v", first)
		}
		second := listAdminWorkspaces(t, api, admin, url.Values{"limit": {"1"}, "cursor": {*first.Page.NextCursor}})
		if len(second.Data) != 1 || second.Data[0].Id == first.Data[0].Id {
			t.Errorf("second page = %+v", second.Data)
		}
		requireError(t, call(t, api, admin, http.MethodGet, "/v1/admin/workspaces?kind=club", nil), http.StatusBadRequest, apierror.BadRequest)
	})

	t.Run("a workspace's page has facts and counts", func(t *testing.T) {
		rec := call(t, api, admin, http.MethodGet, adminWorkspacePath(id), nil)
		requireStatus(t, rec, http.StatusOK)
		d := decode[oapi.AdminWorkspaceDetail](t, rec)
		if d.Workspace.Id != id || d.People != 2 || d.MailingsLast30Days != 0 || d.TimeZone == "" {
			t.Errorf("detail = %+v", d)
		}
		if d.Roles.Owner != 1 || d.Roles.Admin != 1 || d.Roles.Staff != 1 || d.Roles.Volunteer != 1 {
			t.Errorf("roles = %+v", d.Roles)
		}
		if len(d.Owners) != 1 || d.Owners[0].Id != tm.people["owner"].id {
			t.Errorf("owners = %+v", d.Owners)
		}
		requireError(t, call(t, api, admin, http.MethodGet, adminWorkspacePath(uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("suspending asks for a reason and a confirmation", func(t *testing.T) {
		path := adminWorkspacePath(id) + "/suspend"
		requireError(t, call(t, api, admin, http.MethodPost, path, suspensionBody(admin, " ")), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireError(t, call(t, api, admin, http.MethodPost, path, map[string]any{"reason": "Ticket 3001", "confirmation": "stale"}),
			http.StatusBadRequest, apierror.SignInExpired)
		requireError(t, call(t, api, admin, http.MethodPost, path, suspensionBody(staff, "Ticket 3001")),
			http.StatusBadRequest, apierror.SignInExpired)
		requireError(t, call(t, api, admin, http.MethodPost, adminWorkspacePath(uuid.New())+"/suspend", suspensionBody(admin, "Ticket 3001")),
			http.StatusNotFound, apierror.NotFound)
		if got := getTenant(t, api, staff, id); got.Billing.SuspendedAt != nil {
			t.Fatalf("suspended by a refused request: %+v", got.Billing)
		}
	})

	t.Run("a suspended workspace is read-only", func(t *testing.T) {
		requireStatus(t, call(t, api, admin, http.MethodPost, adminWorkspacePath(id)+"/suspend", suspensionBody(admin, "Ticket 3002")), http.StatusNoContent)
		got := getTenant(t, api, staff, id)
		if got.Billing.SuspendedAt == nil || !got.Billing.ReadOnly {
			t.Fatalf("billing = %+v", got.Billing)
		}
		requireError(t, call(t, api, staff, http.MethodPost, peoplePath(id), map[string]any{"first_name": "Alex"}),
			http.StatusForbidden, apierror.WorkspaceSuspended)
		requireStatus(t, call(t, api, staff, http.MethodGet, peoplePath(id), nil), http.StatusOK)

		page := listAdminWorkspaces(t, api, admin, url.Values{"q": {name[18:]}, "suspended": {"true"}})
		if len(page.Data) != 1 || page.Data[0].Billing.SuspendedAt == nil {
			t.Errorf("suspended filter = %+v", page.Data)
		}
		if got := listAdminWorkspaces(t, api, admin, url.Values{"q": {name[18:]}, "suspended": {"false"}}); len(got.Data) != 0 {
			t.Errorf("not-suspended filter = %+v", got.Data)
		}

		a, ok := findActivity(t, api, admin, "workspace.suspended")
		if !ok || a.TargetId == nil || *a.TargetId != id || a.Workspace == nil || a.Workspace.Name != name || a.Reason == nil || *a.Reason != "Ticket 3002" {
			t.Errorf("activity = %+v", a)
		}
		events := auditEventsOf(t, api, tm.people["owner"], id, "tenant.suspended")
		if len(events) != 1 || len(events[0].Metadata) != 0 {
			t.Errorf("the workspace's audit log = %+v", events)
		}
	})

	t.Run("suspending again changes nothing", func(t *testing.T) {
		requireStatus(t, call(t, api, admin, http.MethodPost, adminWorkspacePath(id)+"/suspend", suspensionBody(admin, "Ticket 3003")), http.StatusNoContent)
		if events := auditEventsOf(t, api, tm.people["owner"], id, "tenant.suspended"); len(events) != 1 {
			t.Errorf("audit events = %d, want 1", len(events))
		}
	})

	t.Run("lifting the suspension", func(t *testing.T) {
		requireStatus(t, call(t, api, admin, http.MethodPost, adminWorkspacePath(id)+"/unsuspend", suspensionBody(admin, "Ticket 3004")), http.StatusNoContent)
		if got := getTenant(t, api, staff, id); got.Billing.SuspendedAt != nil || got.Billing.ReadOnly {
			t.Fatalf("billing = %+v", got.Billing)
		}
		requireStatus(t, call(t, api, staff, http.MethodPost, peoplePath(id), map[string]any{"first_name": "Alex"}), http.StatusCreated)
		if _, ok := findActivity(t, api, admin, "workspace.unsuspended"); !ok {
			t.Error("no workspace.unsuspended entry")
		}
	})
}

// A mailing still sending when Writ suspends the workspace sends no more.
func TestMailingStopsWhenSuspended(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	platformAdmin := newPlatformAdmin(t, api)
	putMailSettings(t, api, admin, tenant)
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	m := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Notice", "require_opt_in": false, "en": map[string]any{"subject": "Notice", "body": "Body"},
	})
	sendMailing(t, api, admin, tenant, m.Id)
	requireStatus(t, call(t, api, platformAdmin, http.MethodPost, adminWorkspacePath(tenant)+"/suspend", suspensionBody(platformAdmin, "Ticket 3010")), http.StatusNoContent)

	box := &outbox{}
	if err := sendDirectly(t, box, messaging.SendArgs{TenantID: tenant, MailingID: m.Id, UserID: admin.id}); err != nil {
		t.Fatal(err)
	}
	if box.count() != 0 {
		t.Errorf("%d sent", box.count())
	}
	if got := getMailing(t, api, staff, tenant, m.Id); got.Status != oapi.MailingStatusCancelled || got.Stats.Cancelled != 1 {
		t.Errorf("mailing = %+v", got)
	}
	found := false
	for _, a := range auditActions(t, tenant, owner) {
		found = found || strings.HasPrefix(a, "mailing.cancelled by "+uuid.Nil.String()) && strings.Contains(a, `"reason": "suspended"`)
	}
	if !found {
		t.Error("the cancellation is not in the audit log")
	}
}
