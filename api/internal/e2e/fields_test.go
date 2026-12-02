package e2e

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func fieldsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/custom-fields"
}

func fieldPath(tenantID, fieldID uuid.UUID) string {
	return fieldsPath(tenantID) + "/" + fieldID.String()
}

func addField(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.CustomField {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, fieldsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.CustomField](t, rec)
}

func TestCustomFields(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id

	ward := addField(t, api, admin, tenant, map[string]any{"label": " Ward ", "kind": "text"})
	if ward.Label != "Ward" || ward.Kind != oapi.Text || len(ward.Options) != 0 {
		t.Errorf("field = %+v", ward)
	}
	when := addField(t, api, admin, tenant, map[string]any{"label": "Best time", "kind": "choice", "options": []string{"Morning", "Evening"}})
	born := addField(t, api, admin, tenant, map[string]any{"label": "Date of birth", "kind": "date"})
	kids := addField(t, api, admin, tenant, map[string]any{"label": "Children", "kind": "number"})
	vet := addField(t, api, admin, tenant, map[string]any{"label": "Veteran", "kind": "yes_no"})

	t.Run("listed in the order they were made", func(t *testing.T) {
		var labels []string
		for _, limit := range []string{"2", "100"} {
			labels = nil
			path := fieldsPath(tenant) + "?limit=" + limit
			for {
				rec := call(t, api, staff, http.MethodGet, path, nil)
				requireStatus(t, rec, http.StatusOK)
				page := decode[oapi.CustomFieldList](t, rec)
				for _, f := range page.Data {
					labels = append(labels, f.Label)
				}
				if page.Page.NextCursor == nil {
					break
				}
				path = fieldsPath(tenant) + "?limit=" + limit + "&cursor=" + *page.Page.NextCursor
			}
			want := []string{"Ward", "Best time", "Date of birth", "Children", "Veteran"}
			if len(labels) != len(want) {
				t.Fatalf("limit %s: labels = %v", limit, labels)
			}
			for i := range want {
				if labels[i] != want[i] {
					t.Errorf("limit %s: labels = %v, want %v", limit, labels, want)
					break
				}
			}
		}
	})

	t.Run("values on a person", func(t *testing.T) {
		alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "fields": map[string]any{
			ward.Id.String(): "Ward 7", when.Id.String(): "evening", born.Id.String(): "1950-02-28",
			kids.Id.String(): 2, vet.Id.String(): true,
		}})
		f := alex.Fields
		if f[ward.Id.String()] != "Ward 7" || f[when.Id.String()] != "Evening" || f[born.Id.String()] != "1950-02-28" ||
			f[kids.Id.String()] != float64(2) || f[vet.Id.String()] != true || len(f) != 5 {
			t.Errorf("fields = %v", f)
		}

		// Only the values given change; null clears one.
		rec := call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), map[string]any{"fields": map[string]any{
			ward.Id.String(): nil, kids.Id.String(): 3,
		}})
		requireStatus(t, rec, http.StatusOK)
		f = decode[oapi.Person](t, rec).Fields
		if _, ok := f[ward.Id.String()]; ok || f[kids.Id.String()] != float64(3) || f[vet.Id.String()] != true || len(f) != 4 {
			t.Errorf("after the change = %v", f)
		}

		for _, values := range []map[string]any{
			{kids.Id.String(): "three"},
			{born.Id.String(): "28/02/1950"},
			{when.Id.String(): "Night"},
			{vet.Id.String(): "yes"},
			{uuid.NewString(): "x"},
			{"not-an-id": "x"},
		} {
			requireError(t, call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), map[string]any{"fields": values}),
				http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		if got := getPerson(t, api, staff, tenant, alex.Id).Fields; len(got) != 4 {
			t.Errorf("refused changes were made: %v", got)
		}
	})

	t.Run("changing a field", func(t *testing.T) {
		sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "fields": map[string]any{when.Id.String(): "Morning"}})
		// Staff may not change fields.
		requireError(t, call(t, api, staff, http.MethodPatch, fieldPath(tenant, when.Id), map[string]any{"label": "x"}),
			http.StatusForbidden, apierror.PermissionDenied)
		// Adding and reordering options is fine.
		rec := call(t, api, admin, http.MethodPatch, fieldPath(tenant, when.Id), map[string]any{
			"label": "Best time to call", "options": []string{"Evening", "Afternoon", "Morning"},
		})
		requireStatus(t, rec, http.StatusOK)
		if got := decode[oapi.CustomField](t, rec); got.Label != "Best time to call" || len(got.Options) != 3 {
			t.Errorf("field = %+v", got)
		}
		// Removing an option someone has is refused; one nobody has is not.
		requireError(t, call(t, api, admin, http.MethodPatch, fieldPath(tenant, when.Id), map[string]any{"options": []string{"Evening", "Afternoon"}}),
			http.StatusConflict, apierror.Conflict)
		requireStatus(t, call(t, api, admin, http.MethodPatch, fieldPath(tenant, when.Id), map[string]any{"options": []string{"Evening", "Morning"}}),
			http.StatusOK)
		if got := getPerson(t, api, staff, tenant, sam.Id).Fields[when.Id.String()]; got != "Morning" {
			t.Errorf("Sam's value = %v", got)
		}
		// Labels are unique ignoring case; options only for choice fields.
		requireError(t, call(t, api, admin, http.MethodPatch, fieldPath(tenant, when.Id), map[string]any{"label": "WARD"}),
			http.StatusConflict, apierror.Conflict)
		requireError(t, call(t, api, admin, http.MethodPost, fieldsPath(tenant), map[string]any{"label": "ward", "kind": "text"}),
			http.StatusConflict, apierror.Conflict)
		for _, body := range []map[string]any{
			{"label": "Odd", "kind": "text", "options": []string{"a"}},
			{"label": "Odd", "kind": "choice"},
			{"label": "Odd", "kind": "colour"},
			{"label": "", "kind": "text"},
			{"kind": "text"},
		} {
			requireError(t, call(t, api, admin, http.MethodPost, fieldsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		requireError(t, call(t, api, admin, http.MethodPatch, fieldPath(tenant, ward.Id), map[string]any{}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
	})

	t.Run("deleting a field hides its values", func(t *testing.T) {
		pat := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Pat", "fields": map[string]any{vet.Id.String(): false}})
		requireError(t, call(t, api, staff, http.MethodDelete, fieldPath(tenant, vet.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireStatus(t, call(t, api, admin, http.MethodDelete, fieldPath(tenant, vet.Id), nil), http.StatusNoContent)
		if _, ok := getPerson(t, api, staff, tenant, pat.Id).Fields[vet.Id.String()]; ok {
			t.Error("a deleted field's value is shown")
		}
		requireError(t, call(t, api, admin, http.MethodDelete, fieldPath(tenant, vet.Id), nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodPatch, personPath(tenant, pat.Id), map[string]any{"fields": map[string]any{vet.Id.String(): true}}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		// Its label is free again.
		addField(t, api, admin, tenant, map[string]any{"label": "Veteran", "kind": "yes_no"})
	})

	t.Run("audit events", func(t *testing.T) {
		var actions []string
		for _, e := range eventsAbout(t, tenant, admin, "custom_field") {
			actions = append(actions, e.action)
			if e.action == "field.deleted" && (e.entity != vet.Id || !sameMetadata(e.metadata, map[string]any{"people": float64(2)})) {
				t.Errorf("delete event = %+v", e)
			}
		}
		want := map[string]int{"field.created": 6, "field.updated": 2, "field.deleted": 1}
		got := map[string]int{}
		for _, a := range actions {
			got[a]++
		}
		for action, n := range want {
			if got[action] != n {
				t.Errorf("%s: %d events, want %d (all: %v)", action, got[action], n, actions)
			}
		}
	})

	t.Run("who may", func(t *testing.T) {
		volunteer := tm.people["volunteer"]
		requireError(t, call(t, api, volunteer, http.MethodGet, fieldsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, staff, http.MethodPost, fieldsPath(tenant), map[string]any{"label": "x", "kind": "text"}),
			http.StatusForbidden, apierror.PermissionDenied)
		addField(t, api, tm.people["owner"], tenant, map[string]any{"label": "Owner's field", "kind": "text"})

		owner := tm.people["owner"]
		campaign := createTenant(t, api, owner, "Example Campaign")
		requireError(t, call(t, api, owner, http.MethodPatch, fieldPath(campaign.Id, ward.Id), map[string]any{"label": "x"}),
			http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, owner, http.MethodPost, peoplePath(campaign.Id), map[string]any{
			"first_name": "Sam", "fields": map[string]any{ward.Id.String(): "x"},
		}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	})
}
