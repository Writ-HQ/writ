package e2e

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func organisationsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/organisations"
}

func addOrganisation(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Organisation {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, organisationsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Organisation](t, rec)
}

func linkOrganisation(t *testing.T, api http.Handler, as person, tenantID, personID, orgID uuid.UUID, role string) oapi.PersonOrganisation {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, personPath(tenantID, personID)+"/organisations", map[string]any{"organisation_id": orgID, "role": role})
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.PersonOrganisation](t, rec)
}

func relate(t *testing.T, api http.Handler, as person, tenantID, personID, otherID uuid.UUID, role string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, as, http.MethodPost, personPath(tenantID, personID)+"/relationships", map[string]any{"person_id": otherID, "role": role})
}

func relationshipsOf(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID) []string {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, personPath(tenantID, personID)+"/relationships", nil)
	requireStatus(t, rec, http.StatusOK)
	var out []string
	for _, r := range decode[oapi.RelationshipList](t, rec).Data {
		out = append(out, string(r.Role)+" "+r.Person.FirstName)
	}
	slices.Sort(out)
	return out
}

func organisationsOf(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID) []string {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, personPath(tenantID, personID)+"/organisations", nil)
	requireStatus(t, rec, http.StatusOK)
	var out []string
	for _, l := range decode[oapi.PersonOrganisationList](t, rec).Data {
		out = append(out, l.OrganisationName+": "+l.Role)
	}
	return out
}

func TestOrganisations(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, volunteer, owner := tm.people["staff"], tm.people["volunteer"], tm.people["owner"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Moreau"})
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Tremblay"})

	bank := addOrganisation(t, api, staff, tenant, map[string]any{
		"name": "  Riverside Food Bank ", "email": "info@foodbank.example.ca", "phone": "613 555 0142",
		"website": "https://foodbank.example.ca", "notes": "Open weekdays.\nCall first.",
	})
	if bank.Name != "Riverside Food Bank" || bank.Phone == nil || *bank.Phone != "+16135550142" ||
		bank.Email == nil || bank.Website == nil || bank.Notes != "Open weekdays.\nCall first." {
		t.Errorf("organisation = %+v", bank)
	}
	school := addOrganisation(t, api, staff, tenant, map[string]any{"name": "Example Public School"})
	if school.Email != nil || school.Phone != nil || school.Website != nil || school.Notes != "" {
		t.Errorf("an organisation with only a name = %+v", school)
	}

	t.Run("checks what it is sent", func(t *testing.T) {
		for field, body := range map[string]map[string]any{
			"name":    {"name": "  "},
			"email":   {"name": "Example", "email": "not an address"},
			"phone":   {"name": "Example", "phone": "12"},
			"website": {"name": "Example", "website": "javascript:alert(1)"},
		} {
			rec := call(t, api, staff, http.MethodPost, organisationsPath(tenant), body)
			if raw := rec.Body.String(); !strings.Contains(raw, `"field":"`+field+`"`) {
				t.Errorf("%s: body = %s", field, raw)
			}
			requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
	})

	t.Run("lists by name and searches in the body", func(t *testing.T) {
		list := decode[oapi.OrganisationList](t, call(t, api, staff, http.MethodGet, organisationsPath(tenant), nil)).Data
		if len(list) != 2 || list[0].Id != school.Id || list[1].Id != bank.Id {
			t.Errorf("list = %+v, want by name", list)
		}
		found := decode[oapi.OrganisationList](t, call(t, api, staff, http.MethodPost, organisationsPath(tenant)+"/search", map[string]any{"query": "FOOD"})).Data
		if len(found) != 1 || found[0].Id != bank.Id {
			t.Errorf("search = %+v", found)
		}
		requireError(t, call(t, api, staff, http.MethodPost, organisationsPath(tenant)+"/search", map[string]any{"query": " "}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
	})

	t.Run("changes replace every detail", func(t *testing.T) {
		rec := call(t, api, staff, http.MethodPut, organisationsPath(tenant)+"/"+school.Id.String(), map[string]any{"name": "Example Secondary School", "phone": "6135550100"})
		requireStatus(t, rec, http.StatusOK)
		got := decode[oapi.Organisation](t, rec)
		if got.Name != "Example Secondary School" || got.Phone == nil || *got.Phone != "+16135550100" {
			t.Errorf("after the change = %+v", got)
		}
		rec = call(t, api, staff, http.MethodPut, organisationsPath(tenant)+"/"+school.Id.String(), map[string]any{"name": "Example Secondary School"})
		if got := decode[oapi.Organisation](t, rec); got.Phone != nil {
			t.Errorf("a detail left out stayed: %+v", got)
		}
	})

	t.Run("people are linked with a role, once", func(t *testing.T) {
		link := linkOrganisation(t, api, staff, tenant, alex.Id, bank.Id, " Volunteer coordinator ")
		if link.OrganisationName != "Riverside Food Bank" || link.Role != "Volunteer coordinator" {
			t.Errorf("link = %+v", link)
		}
		linkOrganisation(t, api, staff, tenant, sam.Id, bank.Id, "")
		requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/organisations", map[string]any{"organisation_id": bank.Id}),
			http.StatusConflict, apierror.Conflict)
		requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/organisations", map[string]any{"organisation_id": uuid.New()}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)

		rec := call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id)+"/organisations/"+link.Id.String(), map[string]any{"role": "Treasurer"})
		requireStatus(t, rec, http.StatusOK)
		if got := organisationsOf(t, api, staff, tenant, alex.Id); !slices.Equal(got, []string{"Riverside Food Bank: Treasurer"}) {
			t.Errorf("Alex's organisations = %v", got)
		}
		// Another person's link is not found through Sam.
		requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, sam.Id)+"/organisations/"+link.Id.String(), nil), http.StatusNotFound)

		people := decode[oapi.OrganisationPersonList](t, call(t, api, staff, http.MethodGet, organisationsPath(tenant)+"/"+bank.Id.String()+"/people", nil)).Data
		if len(people) != 2 || people[0].Person.FirstName != "Alex" || people[0].Role != "Treasurer" || people[1].Person.FirstName != "Sam" {
			t.Errorf("the food bank's people = %+v", people)
		}
	})

	t.Run("relationships read from each side", func(t *testing.T) {
		rec := relate(t, api, staff, tenant, alex.Id, sam.Id, "parent")
		requireStatus(t, rec, http.StatusCreated)
		if r := decode[oapi.Relationship](t, rec); r.Role != oapi.Parent || r.Person.Id != sam.Id {
			t.Errorf("relationship = %+v", r)
		}
		requireStatus(t, relate(t, api, staff, tenant, sam.Id, alex.Id, "friend"), http.StatusCreated)
		if got := relationshipsOf(t, api, staff, tenant, alex.Id); !slices.Equal(got, []string{"friend Sam", "parent Sam"}) {
			t.Errorf("Alex's relationships = %v", got)
		}
		if got := relationshipsOf(t, api, staff, tenant, sam.Id); !slices.Equal(got, []string{"child Alex", "friend Alex"}) {
			t.Errorf("Sam's relationships = %v", got)
		}
		// The same relationship from the other side is already there.
		requireError(t, relate(t, api, staff, tenant, sam.Id, alex.Id, "child"), http.StatusConflict, apierror.Conflict)
		requireError(t, relate(t, api, staff, tenant, alex.Id, sam.Id, "friend"), http.StatusConflict, apierror.Conflict)
		requireError(t, relate(t, api, staff, tenant, alex.Id, alex.Id, "friend"), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireError(t, relate(t, api, staff, tenant, alex.Id, sam.Id, "boss"), http.StatusUnprocessableEntity, apierror.ValidationFailed)

		friend := decode[oapi.RelationshipList](t, call(t, api, staff, http.MethodGet, personPath(tenant, sam.Id)+"/relationships", nil)).Data
		var friendID uuid.UUID
		for _, r := range friend {
			if r.Role == oapi.Friend {
				friendID = r.Id
			}
		}
		// Either person can remove it, and it is gone for both.
		requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, alex.Id)+"/relationships/"+friendID.String(), nil), http.StatusNoContent)
		if got := relationshipsOf(t, api, staff, tenant, sam.Id); !slices.Equal(got, []string{"child Alex"}) {
			t.Errorf("Sam's relationships after removing one = %v", got)
		}
	})

	t.Run("merging carries links and relationships over", func(t *testing.T) {
		dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin", "last_name": "Moreau"})
		kid := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Kim", "last_name": "Moreau"})
		linkOrganisation(t, api, staff, tenant, dup.Id, bank.Id, "Driver")   // Alex is linked already
		linkOrganisation(t, api, staff, tenant, dup.Id, school.Id, "Parent") // moves
		requireStatus(t, relate(t, api, staff, tenant, dup.Id, kid.Id, "child"), http.StatusCreated)
		requireStatus(t, relate(t, api, staff, tenant, dup.Id, alex.Id, "sibling"), http.StatusCreated) // between the two: dropped

		rec := call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/merge", map[string]any{"duplicate_id": dup.Id})
		requireStatus(t, rec, http.StatusOK)
		if got := organisationsOf(t, api, staff, tenant, alex.Id); !slices.Equal(got, []string{"Example Secondary School: Parent", "Riverside Food Bank: Treasurer"}) {
			t.Errorf("Alex's organisations after the merge = %v", got)
		}
		if got := relationshipsOf(t, api, staff, tenant, alex.Id); !slices.Equal(got, []string{"child Kim", "parent Sam"}) {
			t.Errorf("Alex's relationships after the merge = %v", got)
		}
		if got := relationshipsOf(t, api, staff, tenant, kid.Id); !slices.Equal(got, []string{"parent Alex"}) {
			t.Errorf("Kim's relationships after the merge = %v", got)
		}
	})

	t.Run("volunteers see none of it", func(t *testing.T) {
		requireStatus(t, call(t, api, volunteer, http.MethodGet, organisationsPath(tenant), nil), http.StatusForbidden)
		requireStatus(t, call(t, api, volunteer, http.MethodGet, personPath(tenant, alex.Id)+"/relationships", nil), http.StatusForbidden)
		requireStatus(t, call(t, api, volunteer, http.MethodPost, organisationsPath(tenant), map[string]any{"name": "Example"}), http.StatusForbidden)
	})

	t.Run("another tenant's organisation is not found", func(t *testing.T) {
		other := newTeam(t, api)
		theirs := addOrganisation(t, api, other.people["staff"], other.tenant.Id, map[string]any{"name": "Example Club"})
		requireStatus(t, call(t, api, staff, http.MethodGet, organisationsPath(tenant)+"/"+theirs.Id.String(), nil), http.StatusNotFound)
		requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/organisations", map[string]any{"organisation_id": theirs.Id}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		theirPerson := addPerson(t, api, other.people["staff"], other.tenant.Id, map[string]any{"first_name": "Jo"})
		requireError(t, relate(t, api, staff, tenant, alex.Id, theirPerson.Id, "friend"), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	})

	t.Run("deleting an organisation unlinks everyone and is audited", func(t *testing.T) {
		requireStatus(t, call(t, api, volunteer, http.MethodDelete, organisationsPath(tenant)+"/"+bank.Id.String(), nil), http.StatusForbidden)
		requireStatus(t, call(t, api, staff, http.MethodDelete, organisationsPath(tenant)+"/"+bank.Id.String(), nil), http.StatusNoContent)
		requireStatus(t, call(t, api, staff, http.MethodGet, organisationsPath(tenant)+"/"+bank.Id.String(), nil), http.StatusNotFound)
		if got := organisationsOf(t, api, staff, tenant, sam.Id); len(got) != 0 {
			t.Errorf("Sam is still linked: %v", got)
		}
		want := "organisation.deleted by " + staff.id.String() + ` {"people": 2}`
		if !slices.Contains(auditActions(t, tenant, owner), want) {
			t.Errorf("audit log = %v, want %q", auditActions(t, tenant, owner), want)
		}
	})
}
