package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func mailTemplatesPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/mail-templates"
}

func mailTemplatePath(tenantID, templateID uuid.UUID) string {
	return mailTemplatesPath(tenantID) + "/" + templateID.String()
}

func createMailTemplate(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.MailTemplate {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, mailTemplatesPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.MailTemplate](t, rec)
}

// requireInvalidField checks a 422 that names one field.
func requireInvalidField(t *testing.T, rec *httptest.ResponseRecorder, field string) {
	t.Helper()
	body := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if body.Details == nil || len(*body.Details) != 1 || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
		t.Errorf("details = %+v, want %s", body.Details, field)
	}
}

func TestMailTemplates(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, volunteer := tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Staff save a template from text, and the team finds it again.
	tpl := createMailTemplate(t, api, staff, tenant, map[string]any{
		"name": "  Monthly update  ",
		"en":   map[string]any{"subject": "Monthly update", "body": "News\r\nfrom the office."},
	})
	if tpl.Name != "Monthly update" || tpl.En == nil || tpl.En.Body != "News\nfrom the office." || tpl.Fr != nil ||
		tpl.CreatedBy != staff.id || tpl.UpdatedBy != staff.id {
		t.Errorf("created = %+v", tpl)
	}
	rec := call(t, api, tm.people["admin"], http.MethodGet, mailTemplatePath(tenant, tpl.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.MailTemplate](t, rec); got.Name != "Monthly update" {
		t.Errorf("got = %+v", got)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, mailTemplatesPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPost, mailTemplatesPath(tenant), map[string]any{"name": "x", "en": map[string]any{"subject": "s", "body": "b"}}),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, mailTemplatePath(tenant, tpl.Id), nil), http.StatusForbidden, apierror.PermissionDenied)

	// A template needs text in one language, from the body or a mailing,
	// not both.
	requireInvalidField(t, call(t, api, staff, http.MethodPost, mailTemplatesPath(tenant), map[string]any{"name": "Empty"}), "en")
	empty := createMailing(t, api, staff, tenant, map[string]any{"name": "Nothing yet"})
	requireInvalidField(t, call(t, api, staff, http.MethodPost, mailTemplatesPath(tenant), map[string]any{"name": "Empty", "mailing_id": empty.Id}), "en")
	requireInvalidField(t, call(t, api, staff, http.MethodPost, mailTemplatesPath(tenant), map[string]any{
		"name": "Both", "mailing_id": empty.Id, "en": map[string]any{"subject": "s", "body": "b"},
	}), "mailing_id")
	requireInvalidField(t, call(t, api, staff, http.MethodPost, mailTemplatesPath(tenant), map[string]any{"name": "Unknown", "mailing_id": uuid.New()}), "mailing_id")

	// Saving a mailing as a template copies its text in both languages.
	hall := createMailing(t, api, staff, tenant, townHall)
	saved := createMailTemplate(t, api, staff, tenant, map[string]any{"name": "Town hall", "mailing_id": hall.Id})
	if saved.En == nil || saved.En.Subject != "Town hall" || saved.Fr == nil || saved.Fr.Subject != "Assemblée publique" {
		t.Errorf("saved from a mailing = %+v", saved)
	}

	// The list is newest first.
	rec = call(t, api, staff, http.MethodGet, mailTemplatesPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.MailTemplatePage](t, rec); len(page.Data) != 2 || page.Data[0].Id != saved.Id || page.Data[1].Id != tpl.Id {
		t.Errorf("list = %+v", page.Data)
	}

	// A mailing started from a template takes a copy of its text.
	m := createMailing(t, api, staff, tenant, map[string]any{"name": "June update", "template_id": saved.Id})
	if m.En == nil || m.En.Body != "Join us on Monday." || m.Fr == nil || m.Fr.Body != "Joignez-vous à nous lundi." {
		t.Errorf("mailing from a template = %+v", m)
	}
	requireInvalidField(t, call(t, api, staff, http.MethodPost, mailingsPath(tenant), map[string]any{
		"name": "Both", "template_id": saved.Id, "en": map[string]any{"subject": "s", "body": "b"},
	}), "template_id")
	requireInvalidField(t, call(t, api, staff, http.MethodPost, mailingsPath(tenant), map[string]any{"name": "Unknown", "template_id": uuid.New()}), "template_id")

	// Changing the template leaves the mailing as it was.
	patch := func(body map[string]any) *httptest.ResponseRecorder {
		return call(t, api, tm.people["admin"], http.MethodPatch, mailTemplatePath(tenant, saved.Id), body)
	}
	rec = patch(map[string]any{"name": "Town hall (June)", "clear": []string{"fr"}})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.MailTemplate](t, rec); got.Name != "Town hall (June)" || got.Fr != nil || got.En == nil || got.UpdatedBy != tm.people["admin"].id {
		t.Errorf("patched = %+v", got)
	}
	if got := getMailing(t, api, staff, tenant, m.Id); got.Fr == nil {
		t.Errorf("the mailing changed with its template: %+v", got)
	}
	requireInvalidField(t, patch(map[string]any{"clear": []string{"en"}}), "en")
	requireError(t, patch(map[string]any{"clear": []string{"en"}, "en": map[string]any{"subject": "a", "body": "b"}}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, volunteer, http.MethodPatch, mailTemplatePath(tenant, saved.Id), map[string]any{"name": "x"}),
		http.StatusForbidden, apierror.PermissionDenied)

	// A deleted template is gone, and nothing can start from it.
	requireError(t, call(t, api, volunteer, http.MethodDelete, mailTemplatePath(tenant, saved.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, staff, http.MethodDelete, mailTemplatePath(tenant, saved.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, mailTemplatePath(tenant, saved.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPatch, mailTemplatePath(tenant, saved.Id), map[string]any{"name": "x"}), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodDelete, mailTemplatePath(tenant, saved.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireInvalidField(t, call(t, api, staff, http.MethodPost, mailingsPath(tenant), map[string]any{"name": "Gone", "template_id": saved.Id}), "template_id")
	if got := getMailing(t, api, staff, tenant, m.Id); got.En == nil {
		t.Errorf("deleting the template changed the mailing: %+v", got)
	}
}

func TestMailTemplateLimit(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, tenant := tm.people["staff"], tm.tenant.Id
	var last oapi.MailTemplate
	for i := range messaging.MaxTemplates {
		last = createMailTemplate(t, api, staff, tenant, map[string]any{
			"name": fmt.Sprintf("Template %d", i), "en": map[string]any{"subject": "s", "body": "b"},
		})
	}
	one := map[string]any{"name": "One more", "en": map[string]any{"subject": "s", "body": "b"}}
	requireError(t, call(t, api, staff, http.MethodPost, mailTemplatesPath(tenant), one), http.StatusConflict, apierror.Conflict)
	// Deleting one makes room.
	requireStatus(t, call(t, api, staff, http.MethodDelete, mailTemplatePath(tenant, last.Id), nil), http.StatusNoContent)
	createMailTemplate(t, api, staff, tenant, one)
	// Pages follow the cursor to the end.
	seen := 0
	path := mailTemplatesPath(tenant) + "?limit=30"
	for {
		rec := call(t, api, staff, http.MethodGet, path, nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.MailTemplatePage](t, rec)
		seen += len(page.Data)
		if page.Page.NextCursor == nil {
			break
		}
		path = mailTemplatesPath(tenant) + "?limit=30&cursor=" + *page.Page.NextCursor
	}
	if seen != messaging.MaxTemplates {
		t.Errorf("paged through %d templates, want %d", seen, messaging.MaxTemplates)
	}
}

func TestMailTemplatesAreThisTenantsOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, tenant := tm.people["staff"], tm.tenant.Id
	tpl := createMailTemplate(t, api, staff, tenant, map[string]any{"name": "Monthly update", "en": map[string]any{"subject": "s", "body": "b"}})

	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	requireError(t, call(t, api, outsider, http.MethodGet, mailTemplatesPath(tenant), nil), http.StatusNotFound, apierror.NotFound)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, mailTemplatePath(tenant, tpl.Id)},
		{http.MethodGet, mailTemplatePath(other.Id, tpl.Id)},
		{http.MethodPatch, mailTemplatePath(other.Id, tpl.Id)},
		{http.MethodDelete, mailTemplatePath(other.Id, tpl.Id)},
	} {
		var body any
		if tc.method == http.MethodPatch {
			body = map[string]any{"name": "Taken"}
		}
		requireError(t, call(t, api, outsider, tc.method, tc.path, body), http.StatusNotFound, apierror.NotFound)
	}
	rec := call(t, api, outsider, http.MethodGet, mailTemplatesPath(other.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.MailTemplatePage](t, rec); len(page.Data) != 0 {
		t.Errorf("the other tenant sees %+v", page.Data)
	}
	// Another tenant can start nothing from this tenant's template, nor
	// save this tenant's mailing as its own.
	requireInvalidField(t, call(t, api, outsider, http.MethodPost, mailingsPath(other.Id), map[string]any{"name": "Taken", "template_id": tpl.Id}), "template_id")
	m := createMailing(t, api, staff, tenant, townHall)
	requireInvalidField(t, call(t, api, outsider, http.MethodPost, mailTemplatesPath(other.Id), map[string]any{"name": "Taken", "mailing_id": m.Id}), "mailing_id")
	rec = call(t, api, staff, http.MethodGet, mailTemplatePath(tenant, tpl.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.MailTemplate](t, rec); got.Name != "Monthly update" {
		t.Errorf("template = %+v", got)
	}
}
