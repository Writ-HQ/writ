package e2e

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Setting a workspace up (decision 0066): the preview, creating with a
// starter set, sections, and who may.

func previewSetup(t *testing.T, api http.Handler, p person, body map[string]any) oapi.WorkspaceSetupPreview {
	t.Helper()
	rec := call(t, api, p, http.MethodPost, "/v1/workspace-setup/preview", body)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.WorkspaceSetupPreview](t, rec)
}

// names lists a tenant's rows in one of the starter tables, as the
// superuser, by name.
func names(t *testing.T, tenantID uuid.UUID, query string) []string {
	t.Helper()
	rows, err := db.Superuser.Query(t.Context(), query, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func TestWhoMayCreateAWorkspace(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin, someone := newPlatformAdmin(t, api), newPerson(t, api)
	if !me(t, api, admin.token).CanCreateWorkspace || me(t, api, someone.token).CanCreateWorkspace {
		t.Error("can_create_workspace: a platform admin may and no one else")
	}
	requireError(t, call(t, api, someone, http.MethodPost, "/v1/workspace-setup/preview",
		map[string]any{"kind": "office", "goals": []string{}, "languages": []string{"en"}}), http.StatusForbidden, apierror.PermissionDenied)

	open := newAPIWith(t, auth.Options{}, tenants.Options{SelfServe: true})
	anyone := newPersonWithEmail(t, open, "sam.example@example.test")
	if !me(t, open, anyone.token).CanCreateWorkspace {
		t.Error("with self-service, anyone signed in with a verified email may")
	}
	previewSetup(t, open, anyone, map[string]any{"kind": "office", "goals": []string{}, "languages": []string{"en"}})
}

func TestPreviewWorkspaceSetup(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)

	// Before choosing, the goals offered: an office takes no payments.
	p := previewSetup(t, api, admin, map[string]any{"kind": "office", "goals": []string{}, "languages": []string{"en", "fr"}})
	if slices.Contains(p.Goals, oapi.SetupGoalPayments) || len(p.Sections) != 0 || len(p.Items) != 2 {
		t.Errorf("an office before choosing: %+v", p)
	}
	if p := previewSetup(t, api, admin, map[string]any{"kind": "charity", "goals": []string{}, "languages": []string{"en"}}); !slices.Contains(p.Goals, oapi.SetupGoalPayments) {
		t.Errorf("a charity is not offered payments: %v", p.Goals)
	}

	p = previewSetup(t, api, admin, map[string]any{"kind": "office", "goals": []string{"requests", "signups"}, "languages": []string{"fr"}})
	if !slices.Equal(p.Sections, []oapi.Section{oapi.SectionMap, oapi.SectionCasework, oapi.SectionTasks, oapi.SectionForms, oapi.SectionEvents}) {
		t.Errorf("sections = %v", p.Sections)
	}
	var housing, form *oapi.StarterItem
	for i := range p.Items {
		switch p.Items[i].Id {
		case "topic.housing":
			housing = &p.Items[i]
		case "form.newsletter":
			form = &p.Items[i]
		}
	}
	if housing == nil || housing.Type != oapi.StarterItemTypeCaseTopic || housing.NameEn != "Housing" || housing.NameFr != "Logement" ||
		form == nil || form.Type != oapi.StarterItemTypeSignupForm {
		t.Errorf("items = %+v", p.Items)
	}

	for name, body := range map[string]map[string]any{
		"payments for an office": {"kind": "office", "goals": []string{"payments"}, "languages": []string{"en"}},
		"no language":            {"kind": "office", "goals": []string{"social"}, "languages": []string{}},
	} {
		rec := call(t, api, admin, http.MethodPost, "/v1/workspace-setup/preview", body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	requireError(t, call(t, api, admin, http.MethodPost, "/v1/workspace-setup/preview",
		map[string]any{"kind": "club", "goals": []string{}, "languages": []string{"en"}}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
}

func TestCreateWorkspaceWithSetup(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)

	rec := call(t, api, admin, http.MethodPost, "/v1/tenants", map[string]any{
		"name": "Example Constituency Office", "kind": "office", "province": "NS", "government_level": "provincial",
		"setup": map[string]any{
			"goals": []string{"requests", "signups", "newsletters"}, "languages": []string{"fr"},
			"items": []string{"tag.newsletter", "topic.housing", "topic.other", "form.newsletter", "template.newsletter"},
		},
	})
	requireStatus(t, rec, http.StatusCreated)
	tenant := decode[oapi.Tenant](t, rec)
	id := tenant.Id

	// The answers, on the tenant: French as its one language, the
	// province's clock, and the sections the goals chose.
	if tenant.DefaultLocale != "fr" || tenant.TimeZone != "America/Halifax" || tenant.Province == nil || *tenant.Province != "NS" ||
		tenant.GovernmentLevel == nil || *tenant.GovernmentLevel != "provincial" || tenant.Sections == nil ||
		!slices.Equal(*tenant.Sections, []oapi.Section{oapi.SectionMap, oapi.SectionCasework, oapi.SectionTasks, oapi.SectionEmail, oapi.SectionForms, oapi.SectionEvents}) {
		t.Errorf("tenant = %+v", tenant)
	}

	// Only the items kept, named in French, the form closed and adding
	// its tag, the template only in French.
	if got := names(t, id, "SELECT name FROM tags WHERE tenant_id = $1"); !slices.Equal(got, []string{"Infolettre"}) {
		t.Errorf("tags = %v", got)
	}
	if got := names(t, id, "SELECT name FROM case_topics WHERE tenant_id = $1"); !slices.Equal(got, []string{"Autre", "Logement"}) {
		t.Errorf("topics = %v", got)
	}
	var status, titleEn, titleFr string
	var formTags int
	err := db.Superuser.QueryRow(t.Context(), `SELECT f.status, f.title_en, f.title_fr, cardinality(f.tag_ids) FROM signup_forms f
		WHERE f.tenant_id = $1 AND f.tag_ids[1] = (SELECT id FROM tags WHERE tenant_id = $1)`, id).Scan(&status, &titleEn, &titleFr, &formTags)
	if err != nil || status != "closed" || titleEn == "" || titleFr == "" || formTags != 1 {
		t.Errorf("form = %s %q %q %d (%v)", status, titleEn, titleFr, formTags, err)
	}
	var subjectEn, subjectFr *string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT subject_en, subject_fr FROM mail_templates WHERE tenant_id = $1", id).Scan(&subjectEn, &subjectFr); err != nil ||
		subjectEn != nil || subjectFr == nil {
		t.Errorf("template = %v %v (%v)", subjectEn, subjectFr, err)
	}

	// Recorded: the tenant, the form, and the setup, with Writ's ids and
	// no names.
	actions := auditActions(t, id, admin)
	if len(actions) != 3 || !strings.HasPrefix(actions[0], "tenant.created") || !strings.HasPrefix(actions[1], "signup_form.created") ||
		!strings.HasPrefix(actions[2], "tenant.setup_applied") || !strings.Contains(actions[2], `"form.newsletter"`) ||
		strings.Contains(actions[2], "Logement") {
		t.Errorf("audit = %v", actions)
	}

	// The checklist leaves out social media, which the office did not
	// choose.
	today := call(t, api, admin, http.MethodGet, "/v1/tenants/"+id.String()+"/today", nil)
	requireStatus(t, today, http.StatusOK)
	if body := today.Body.String(); strings.Contains(body, "connect_social") || !strings.Contains(body, "open_signup_form") {
		t.Errorf("checklist: %s", body)
	}
}

func TestCreateWorkspaceSetupIsAllOrNothing(t *testing.T) {
	api := newAPI(t, auth.Options{})
	admin := newPlatformAdmin(t, api)
	before := len(decode[oapi.TenantList](t, call(t, api, admin, http.MethodGet, "/v1/tenants", nil)).Data)
	for name, setup := range map[string]map[string]any{
		"an item not offered":    {"goals": []string{"social"}, "languages": []string{"en"}, "items": []string{"topic.housing"}},
		"payments for an office": {"goals": []string{"payments"}, "languages": []string{"en"}, "items": []string{}},
	} {
		rec := call(t, api, admin, http.MethodPost, "/v1/tenants", map[string]any{"name": "Example Office", "kind": "office", "setup": setup})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	rec := call(t, api, admin, http.MethodPost, "/v1/tenants", map[string]any{"name": "Example Charity", "kind": "charity", "government_level": "federal"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a level of government for a charity: %d", rec.Code)
	}
	if after := len(decode[oapi.TenantList](t, call(t, api, admin, http.MethodGet, "/v1/tenants", nil)).Data); after != before {
		t.Errorf("refused setups left %d workspaces", after-before)
	}

	// Without setup, a workspace shows every section, as before.
	if tenant := createTenantOfKind(t, api, admin, "Example Business", oapi.TenantKindBusiness); tenant.Sections != nil || tenant.Province != nil {
		t.Errorf("without setup: %+v", tenant)
	}
}

func TestChangeSections(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Advocacy", oapi.TenantKindAdvocacy)
	path := "/v1/tenants/" + tm.tenant.Id.String()

	rec := call(t, api, tm.people["admin"], http.MethodPatch, path, map[string]any{"sections": []string{"shifts", "email", "email"}, "province": "QC"})
	requireStatus(t, rec, http.StatusOK)
	got := decode[oapi.Tenant](t, rec)
	if got.Sections == nil || !slices.Equal(*got.Sections, []oapi.Section{oapi.SectionEmail, oapi.SectionShifts}) || got.Province == nil || *got.Province != "QC" {
		t.Errorf("after the change: %+v", got)
	}
	rec = call(t, api, tm.people["owner"], http.MethodPatch, path, map[string]any{"sections": []string{}})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Tenant](t, rec); got.Sections == nil || len(*got.Sections) != 0 {
		t.Errorf("none chosen: %+v", got.Sections)
	}
	requireError(t, call(t, api, tm.people["staff"], http.MethodPatch, path, map[string]any{"sections": []string{"email"}}),
		http.StatusForbidden, apierror.PermissionDenied)
	if rec := call(t, api, tm.people["owner"], http.MethodPatch, path, map[string]any{"government_level": "municipal"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a level of government for an advocacy group: %d", rec.Code)
	}
	if actions := auditActions(t, tm.tenant.Id, tm.people["owner"]); !strings.Contains(strings.Join(actions, "\n"), `"fields": ["sections", "province"]`) {
		t.Errorf("audit = %v", actions)
	}
}
