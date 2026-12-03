package e2e

import (
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func listsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/lists"
}

func listPath(tenantID, listID uuid.UUID) string {
	return listsPath(tenantID) + "/" + listID.String()
}

func makeList(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, name string, filter map[string]any) oapi.List {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, listsPath(tenantID), map[string]any{"name": name, "filter": filter})
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.List](t, rec)
}

// listedNames follows every page of a list's people and returns their
// first names, sorted.
func listedNames(t *testing.T, api http.Handler, as person, tenantID, listID uuid.UUID) []string {
	t.Helper()
	names := []string{}
	path := listPath(tenantID, listID) + "/people?limit=2"
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("too many pages")
		}
		rec := call(t, api, as, http.MethodGet, path, nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.PersonList](t, rec)
		for _, p := range page.Data {
			names = append(names, p.FirstName)
		}
		if page.Page.NextCursor == nil {
			sort.Strings(names)
			return names
		}
		path = listPath(tenantID, listID) + "/people?limit=2&cursor=" + *page.Page.NextCursor
	}
}

func TestListsThatUpdateThemselves(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id

	housing := addTag(t, api, staff, tenant, "Housing")
	transit := addTag(t, api, staff, tenant, "Transit")
	ward := addField(t, api, admin, tenant, map[string]any{"label": "Ward", "kind": "choice", "options": []string{"Ward 7", "Ward 8"}})
	lakeview := map[string]any{"line1": "1 Example St", "city": "Lakeview", "region": "ON", "postal_code": "K1A 0A1"}
	elsewhere := map[string]any{"line1": "2 Example St", "city": "Riverside", "region": "ON", "postal_code": "K2B 1B1"}

	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "language": "fr", "address": lakeview,
		"emails": []string{"alex@example.test"}, "tag_ids": []uuid.UUID{housing.Id}, "fields": map[string]any{ward.Id.String(): "Ward 7"}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "language": "en", "address": lakeview,
		"phones": []map[string]any{{"number": "613-555-0101"}}, "tag_ids": []uuid.UUID{transit.Id}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Lee", "language": "fr", "address": elsewhere,
		"emails": []string{"lee@example.test"}, "fields": map[string]any{ward.Id.String(): "Ward 8"}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo"})
	recordConsent(t, api, staff, tenant, alex.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "signup_form"})

	tests := []struct {
		name   string
		filter map[string]any
		want   []string
	}{
		{"everyone", map[string]any{}, []string{"Alex", "Jo", "Lee", "Sam"}},
		{"French speakers", map[string]any{"language": "fr"}, []string{"Alex", "Lee"}},
		{"language not known", map[string]any{"language": "unknown"}, []string{"Jo"}},
		{"either tag", map[string]any{"tag_ids": []uuid.UUID{housing.Id, transit.Id}}, []string{"Alex", "Sam"}},
		{"Lakeview", map[string]any{"city": "LAKEVIEW"}, []string{"Alex", "Sam"}},
		{"postal area", map[string]any{"postal_prefix": "k2b"}, []string{"Lee"}},
		{"opted in to email", map[string]any{"consent": map[string]any{"channel": "email", "status": "opted_in"}}, []string{"Alex"}},
		{"not asked about email", map[string]any{"consent": map[string]any{"channel": "email", "status": "not_asked"}}, []string{"Jo", "Lee", "Sam"}},
		{"in Ward 8", map[string]any{"fields": []map[string]any{{"field_id": ward.Id, "value": "ward 8"}}}, []string{"Lee"}},
		{"with a phone", map[string]any{"has_phone": true}, []string{"Sam"}},
		{"without an email", map[string]any{"has_email": false}, []string{"Jo", "Sam"}},
		{"French speakers in Lakeview with email", map[string]any{"language": "fr", "city": "Lakeview", "has_email": true}, []string{"Alex"}},
	}
	for _, tt := range tests {
		l := makeList(t, api, staff, tenant, tt.name, tt.filter)
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}

	t.Run("a list updates itself", func(t *testing.T) {
		l := makeList(t, api, staff, tenant, "Housing", map[string]any{"tag_ids": []uuid.UUID{housing.Id}})
		addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin", "tag_ids": []uuid.UUID{housing.Id}})
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, []string{"Alex", "Robin"}) {
			t.Errorf("after adding Robin = %v", got)
		}
		requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNoContent)
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, []string{"Robin"}) {
			t.Errorf("after deleting Alex = %v", got)
		}
		requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/restore", nil), http.StatusOK)
	})

	t.Run("changing and deleting", func(t *testing.T) {
		l := makeList(t, api, staff, tenant, "To change", map[string]any{"language": "en"})
		if l.Filter.Language == nil || *l.Filter.Language != oapi.PersonLanguageEn {
			t.Errorf("filter = %+v", l.Filter)
		}
		rec := call(t, api, staff, http.MethodPatch, listPath(tenant, l.Id), map[string]any{"name": "Changed", "filter": map[string]any{"city": "Riverside"}})
		requireStatus(t, rec, http.StatusOK)
		changed := decode[oapi.List](t, rec)
		if changed.Name != "Changed" || changed.Filter.Language != nil || changed.Filter.City == nil || *changed.Filter.City != "Riverside" {
			t.Errorf("changed = %+v", changed)
		}
		if got := listedNames(t, api, staff, tenant, l.Id); !slices.Equal(got, []string{"Lee"}) {
			t.Errorf("after the change = %v", got)
		}
		requireError(t, call(t, api, staff, http.MethodPatch, listPath(tenant, l.Id), map[string]any{"name": "everyone"}),
			http.StatusConflict, apierror.Conflict)
		requireError(t, call(t, api, staff, http.MethodPatch, listPath(tenant, l.Id), map[string]any{}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireStatus(t, call(t, api, staff, http.MethodDelete, listPath(tenant, l.Id), nil), http.StatusNoContent)
		requireError(t, call(t, api, staff, http.MethodGet, listPath(tenant, l.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)
	})

	t.Run("validation", func(t *testing.T) {
		for _, body := range []map[string]any{
			{"name": ""},
			{"name": strings.Repeat("x", 81)},
			{"name": "x", "filter": map[string]any{"language": "de"}},
			{"name": "x", "filter": map[string]any{"tag_ids": []uuid.UUID{uuid.New()}}},
			{"name": "x", "filter": map[string]any{"fields": []map[string]any{{"field_id": uuid.New(), "value": "x"}}}},
			{"name": "x", "filter": map[string]any{"fields": []map[string]any{{"field_id": ward.Id, "value": "Ward 9"}}}},
			{"name": "x", "filter": map[string]any{"fields": []map[string]any{{"field_id": ward.Id, "value": nil}}}},
			{"name": "x", "filter": map[string]any{"postal_prefix": "K1%"}},
			{"name": "x", "filter": map[string]any{"consent": map[string]any{"channel": "fax", "status": "opted_in"}}},
		} {
			requireError(t, call(t, api, staff, http.MethodPost, listsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		requireError(t, call(t, api, staff, http.MethodPost, listsPath(tenant), map[string]any{"name": "EVERYONE"}), http.StatusConflict, apierror.Conflict)
	})
}

func TestVolunteersSeeOnlyTheirLists(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, volunteer := tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "language": "fr"})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "language": "en"})
	french := makeList(t, api, staff, tenant, "French speakers", map[string]any{"language": "fr"})
	english := makeList(t, api, staff, tenant, "English speakers", map[string]any{"language": "en"})

	volunteerLists := func() []string {
		rec := call(t, api, volunteer, http.MethodGet, listsPath(tenant), nil)
		requireStatus(t, rec, http.StatusOK)
		var names []string
		for _, l := range decode[oapi.ListPage](t, rec).Data {
			names = append(names, l.Name)
		}
		return names
	}

	// Nothing assigned: no lists, and every list is 404.
	if got := volunteerLists(); len(got) != 0 {
		t.Errorf("unassigned volunteer sees %v", got)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, french.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, french.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)

	// Assigned one list: they see it and its people, and nothing else.
	if french.AssigneesVersion != 1 {
		t.Errorf("a new list's assignees_version = %d, want 1", french.AssigneesVersion)
	}
	rec := call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{volunteer.id}, "version": 1})
	requireStatus(t, rec, http.StatusOK)
	assigned := decode[oapi.List](t, rec)
	if got := assigned.Assignees; len(got) != 1 || got[0].Id != volunteer.id || got[0].DisplayName != "Example volunteer" {
		t.Errorf("assignees = %+v", got)
	}
	if assigned.AssigneesVersion != 2 {
		t.Errorf("assignees_version after a change = %d, want 2", assigned.AssigneesVersion)
	}
	// A change made from the old version is refused, and changes nothing.
	requireError(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{}, "version": 1}),
		http.StatusConflict, apierror.Conflict)
	if got := volunteerLists(); !slices.Equal(got, []string{"French speakers"}) {
		t.Errorf("volunteer sees %v", got)
	}
	if got := listedNames(t, api, volunteer, tenant, french.Id); !slices.Equal(got, []string{"Alex"}) {
		t.Errorf("volunteer's list = %v", got)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, english.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)
	// Still no people, tags or anyone outside the list.
	requireError(t, call(t, api, volunteer, http.MethodGet, peoplePath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	// And no managing lists.
	requireError(t, call(t, api, volunteer, http.MethodPost, listsPath(tenant), map[string]any{"name": "Mine"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{}, "version": 2}),
		http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodDelete, listPath(tenant, french.Id), nil), http.StatusForbidden, apierror.PermissionDenied)

	// Taken off it: 404 again.
	requireStatus(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{}, "version": 2}), http.StatusOK)
	requireError(t, call(t, api, volunteer, http.MethodGet, listPath(tenant, french.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)

	// Only active members may be assigned.
	stranger := newPerson(t, api)
	requireError(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{stranger.id}, "version": 3}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, staff, http.MethodPut, listPath(tenant, french.Id)+"/assignees", map[string]any{"user_ids": []uuid.UUID{volunteer.id, volunteer.id}, "version": 3}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Each change of assignees is in the audit log, with ids only.
	events := eventsAbout(t, tenant, staff, "list")
	if len(events) != 2 || events[0].action != "list.assignees_changed" || events[1].action != "list.assignees_changed" {
		t.Fatalf("audit events = %+v", events)
	}
	added, _ := events[0].metadata["added"].([]any)
	removed, _ := events[1].metadata["removed"].([]any)
	if len(added) != 1 || added[0] != volunteer.id.String() || len(removed) != 1 || removed[0] != volunteer.id.String() {
		t.Errorf("audit metadata = %+v, %+v", events[0].metadata, events[1].metadata)
	}

	// Another tenant cannot reach the list.
	owner := tm.people["owner"]
	campaign := createTenant(t, api, owner, "Example Campaign")
	requireError(t, call(t, api, owner, http.MethodGet, listPath(campaign.Id, french.Id)+"/people", nil), http.StatusNotFound, apierror.NotFound)
}

// A member who leaves or is removed is taken off every list, so being
// invited again does not bring the lists back.
func TestRemovedMembersLoseTheirLists(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	list := makeList(t, api, staff, tenant, "Doors to knock", map[string]any{"language": "fr"})
	requireStatus(t, call(t, api, staff, http.MethodPut, listPath(tenant, list.Id)+"/assignees",
		map[string]any{"user_ids": []uuid.UUID{volunteer.id, staff.id}, "version": 1}), http.StatusOK)

	requireStatus(t, call(t, api, owner, http.MethodDelete, memberPath(tenant, tm.ids["volunteer"]), nil), http.StatusNoContent)

	rec := call(t, api, staff, http.MethodGet, listPath(tenant, list.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	got := decode[oapi.List](t, rec)
	if len(got.Assignees) != 1 || got.Assignees[0].Id != staff.id {
		t.Errorf("assignees after removing the volunteer = %+v, want only staff", got.Assignees)
	}

	// Leaving does the same.
	requireStatus(t, call(t, api, staff, http.MethodDelete, memberPath(tenant, tm.ids["staff"]), nil), http.StatusNoContent)
	rec = call(t, api, owner, http.MethodGet, listPath(tenant, list.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.List](t, rec).Assignees; len(got) != 0 {
		t.Errorf("assignees after staff left = %+v, want none", got)
	}
}
