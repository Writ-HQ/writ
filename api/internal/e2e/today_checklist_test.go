package e2e

import (
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// checklistOf is the checklist as "item done" pairs, nil when there is none.
func checklistOf(today oapi.Today) map[oapi.ChecklistItemKind]bool {
	if today.Checklist == nil {
		return nil
	}
	out := map[oapi.ChecklistItemKind]bool{}
	for _, s := range *today.Checklist {
		out[s.Item] = s.Done
	}
	return out
}

// The getting-started checklist (decision 0049): owners and admins see
// the items they can do, each ticked off by what the workspace holds,
// until every item is done or one of them hides it for everyone.
func TestTodayChecklist(t *testing.T) {
	api := newAPI(t, auth.Options{})
	owner := newPlatformAdmin(t, api)
	tenant := createTenantOfKind(t, api, owner, "Example Office", oapi.TenantKindOffice).Id

	// A new workspace: everything to do, in order.
	today := getToday(t, api, owner, tenant)
	if today.Checklist == nil {
		t.Fatal("a new workspace has no checklist")
	}
	var order []oapi.ChecklistItemKind
	for _, s := range *today.Checklist {
		order = append(order, s.Item)
		if s.Done {
			t.Errorf("%s is done in a new workspace", s.Item)
		}
	}
	want := []oapi.ChecklistItemKind{oapi.AddPeople, oapi.InviteTeam, oapi.ConnectSocial, oapi.OpenSignupForm, oapi.SendMailing}
	if !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}

	// Each item ticks itself off.
	sam := addPerson(t, api, owner, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	recordConsent(t, api, owner, tenant, sam.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
	invite(t, api, owner, tenant, "staff@example.test", "staff")
	connectSocial(t, api, owner, tenant, "code-"+uuid.NewString())
	got := checklistOf(getToday(t, api, owner, tenant))
	for item, done := range map[oapi.ChecklistItemKind]bool{
		oapi.AddPeople: true, oapi.InviteTeam: true, oapi.ConnectSocial: true, oapi.OpenSignupForm: false, oapi.SendMailing: false,
	} {
		if got[item] != done {
			t.Errorf("%s done = %v, want %v", item, got[item], done)
		}
	}

	// A closed form does not count; an open one does (it needs the mail
	// settings, as sending does).
	putMailSettings(t, api, owner, tenant)
	createSignupForm(t, api, owner, tenant, with(newsletter, map[string]any{"name": "Events", "status": "closed"}))
	if checklistOf(getToday(t, api, owner, tenant))[oapi.OpenSignupForm] {
		t.Error("a closed form ticked off open_signup_form")
	}
	createSignupForm(t, api, owner, tenant, newsletter)
	if !checklistOf(getToday(t, api, owner, tenant))[oapi.OpenSignupForm] {
		t.Error("an open form did not tick off open_signup_form")
	}

	// A draft does not count; sending does, and then there is nothing left.
	draft := createMailing(t, api, owner, tenant, townHall)
	if checklistOf(getToday(t, api, owner, tenant))[oapi.SendMailing] {
		t.Error("a draft ticked off send_mailing")
	}
	sendMailing(t, api, owner, tenant, draft.Id)
	if c := getToday(t, api, owner, tenant).Checklist; c != nil {
		t.Errorf("checklist with everything done = %+v, want null", *c)
	}
}

// Who sees the checklist, and hiding it for everyone.
func TestTodayChecklistRolesAndHiding(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	path := "/v1/tenants/" + tenant.String()

	// The team already has members, so inviting is done.
	for name, p := range map[string]person{"owner": owner, "admin": admin} {
		got := checklistOf(getToday(t, api, p, tenant))
		if got == nil || !got[oapi.InviteTeam] || got[oapi.AddPeople] {
			t.Errorf("%s's checklist = %v", name, got)
		}
	}
	// Staff and volunteers can do none of the items.
	for name, p := range map[string]person{"staff": staff, "volunteer": volunteer} {
		if c := getToday(t, api, p, tenant).Checklist; c != nil {
			t.Errorf("%s has a checklist: %+v", name, *c)
		}
	}

	// Staff cannot hide it.
	requireError(t, call(t, api, staff, http.MethodPatch, path, map[string]any{"checklist_hidden": true}), http.StatusForbidden, apierror.PermissionDenied)

	// An admin hides it for everyone; the tenant says so; it is audited.
	rec := call(t, api, admin, http.MethodPatch, path, map[string]any{"checklist_hidden": true})
	requireStatus(t, rec, http.StatusOK)
	if !decode[oapi.Tenant](t, rec).ChecklistHidden {
		t.Error("the tenant does not say the checklist is hidden")
	}
	if c := getToday(t, api, owner, tenant).Checklist; c != nil {
		t.Errorf("hidden, but the owner still has a checklist: %+v", *c)
	}
	actions := auditActions(t, tenant, owner)
	if !slices.Contains(actions, "tenant.updated by "+admin.id.String()+` {"fields": ["checklist_hidden"]}`) {
		t.Errorf("audit = %v", actions)
	}

	// Another workspace is not affected.
	other := createTenantOfKind(t, api, owner, "Example Campaign", oapi.TenantKindCampaign).Id
	if getToday(t, api, owner, other).Checklist == nil {
		t.Error("hiding in one workspace hid it in another")
	}

	// The owner shows it again.
	rec = call(t, api, owner, http.MethodPatch, path, map[string]any{"checklist_hidden": false})
	requireStatus(t, rec, http.StatusOK)
	if decode[oapi.Tenant](t, rec).ChecklistHidden || getToday(t, api, owner, tenant).Checklist == nil {
		t.Error("showing the checklist again did not bring it back")
	}
}
