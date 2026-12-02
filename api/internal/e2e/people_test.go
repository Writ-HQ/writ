package e2e

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Everyone and everything here is fictional. Phone numbers are in the
// 555-01xx range set aside for fiction.

func peoplePath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/people"
}

func personPath(tenantID, personID uuid.UUID) string {
	return peoplePath(tenantID) + "/" + personID.String()
}

func householdPath(tenantID, householdID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/households/" + householdID.String()
}

func tagsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/tags"
}

func tagPath(tenantID, tagID uuid.UUID) string {
	return tagsPath(tenantID) + "/" + tagID.String()
}

// addPerson adds a person to the tenant as p and requires 201.
func addPerson(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Person {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, peoplePath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Person](t, rec)
}

func getPerson(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID) oapi.Person {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, personPath(tenantID, personID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Person](t, rec)
}

func addTag(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, name string) oapi.Tag {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, tagsPath(tenantID), map[string]any{"name": name})
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Tag](t, rec)
}

// listPeople follows every page of GET /people with the query, and
// returns the names in the order given.
func listPeople(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query url.Values) []string {
	t.Helper()
	var names []string
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("too many pages")
		}
		rec := call(t, api, as, http.MethodGet, peoplePath(tenantID)+"?"+query.Encode(), nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.PersonList](t, rec)
		for _, p := range page.Data {
			names = append(names, strings.TrimSpace(p.FirstName+" "+p.LastName))
		}
		if page.Page.NextCursor == nil {
			return names
		}
		query.Set("cursor", *page.Page.NextCursor)
	}
}

// search follows every page of a search and returns the names found.
func search(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) []string {
	t.Helper()
	names := []string{}
	for pages := 0; ; pages++ {
		if pages > 20 {
			t.Fatal("too many pages")
		}
		rec := call(t, api, as, http.MethodPost, peoplePath(tenantID)+"/search", body)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.PersonList](t, rec)
		for _, p := range page.Data {
			names = append(names, strings.TrimSpace(p.FirstName+" "+p.LastName))
		}
		if page.Page.NextCursor == nil {
			return names
		}
		body["cursor"] = *page.Page.NextCursor
	}
}

var exampleAddress = map[string]any{
	"line1": "100 Example Street", "city": "St. John's", "region": "nl", "postal_code": "a1a1a1",
}

func TestAddAndReadAPerson(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	housing := addTag(t, api, staff, tenant, "Housing")

	alex := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "  Alex ", "last_name": "Moreau", "language": "fr",
		"emails": []string{"alex.moreau@example.test", "alex@work.example.test"},
		"phones": []map[string]any{
			{"number": "709-555-0142", "kind": "mobile"},
			{"number": "+44 20 7946 0958"},
		},
		"tag_ids": []uuid.UUID{housing.Id},
		"address": exampleAddress,
	})
	if alex.FirstName != "Alex" || alex.LastName != "Moreau" || alex.Language != oapi.PersonLanguageFr {
		t.Errorf("person = %+v", alex)
	}
	if !slices.Equal(alex.Emails, []string{"alex.moreau@example.test", "alex@work.example.test"}) {
		t.Errorf("emails = %v", alex.Emails)
	}
	wantPhones := []oapi.Phone{{Number: "+17095550142", Kind: oapi.PhoneKindMobile}, {Number: "+442079460958", Kind: oapi.PhoneKindOther}}
	if !slices.Equal(alex.Phones, wantPhones) {
		t.Errorf("phones = %v, want %v", alex.Phones, wantPhones)
	}
	if len(alex.Tags) != 1 || alex.Tags[0].Id != housing.Id || alex.Tags[0].Name != "Housing" {
		t.Errorf("tags = %+v", alex.Tags)
	}
	if alex.Household == nil {
		t.Fatal("no household")
	}
	a := alex.Household.Address
	if a.Line1 != "100 Example Street" || a.City != "St. John's" || *a.Region != "NL" || *a.PostalCode != "A1A 1A1" ||
		a.Country != "CA" || a.Line2 != nil {
		t.Errorf("address = %+v", a)
	}
	if got := getPerson(t, api, staff, tenant, alex.Id); got.Id != alex.Id || !slices.Equal(got.Phones, wantPhones) ||
		got.Household == nil || got.Household.Id != alex.Household.Id {
		t.Errorf("read back = %+v", got)
	}

	t.Run("with only a phone number, and no household", func(t *testing.T) {
		p := addPerson(t, api, staff, tenant, map[string]any{"phones": []map[string]any{{"number": "613 555 0199"}}})
		if p.FirstName != "" || p.LastName != "" || p.Language != oapi.PersonLanguageUnknown || p.Household != nil ||
			len(p.Emails) != 0 || len(p.Tags) != 0 {
			t.Errorf("person = %+v", p)
		}
	})

	t.Run("validation", func(t *testing.T) {
		tests := []struct {
			name  string
			body  any
			field string
		}{
			{"nothing to know them by", map[string]any{"language": "en"}, "first_name"},
			{"an empty body", map[string]any{}, "first_name"},
			{"a bad email address", map[string]any{"emails": []string{"alex.example.test"}}, "emails[0]"},
			{"a bad phone number", map[string]any{"phones": []map[string]any{{"number": "12"}}}, "phones[0].number"},
			{"an unknown phone kind", map[string]any{"phones": []map[string]any{{"number": "613 555 0199", "kind": "pager"}}}, "phones[0].kind"},
			{"an unknown language", map[string]any{"first_name": "Sam", "language": "de"}, "language"},
			{"a name too long", map[string]any{"first_name": strings.Repeat("x", 101)}, "first_name"},
			{"no province", map[string]any{"first_name": "Sam", "address": map[string]any{"line1": "1 Example St", "city": "Ottawa"}}, "address.region"},
			{"a bad postal code", map[string]any{"first_name": "Sam",
				"address": map[string]any{"line1": "1 Example St", "city": "Ottawa", "region": "ON", "postal_code": "12345"}}, "address.postal_code"},
			{"address and household", map[string]any{"first_name": "Sam", "address": exampleAddress, "household_id": alex.Household.Id}, "household_id"},
			{"an unknown household", map[string]any{"first_name": "Sam", "household_id": uuid.New()}, "household_id"},
			{"an unknown tag", map[string]any{"first_name": "Sam", "tag_ids": []uuid.UUID{uuid.New()}}, "tag_ids"},
			{"a repeated tag", map[string]any{"first_name": "Sam", "tag_ids": []uuid.UUID{housing.Id, housing.Id}}, "tag_ids[1]"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				rec := call(t, api, staff, http.MethodPost, peoplePath(tenant), tt.body)
				body := requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
				if body.Details == nil || len(*body.Details) != 1 || *(*body.Details)[0].Field != tt.field {
					t.Errorf("details = %+v, want one on %s", body.Details, tt.field)
				}
			})
		}
		// An error never repeats what was typed.
		rec := call(t, api, staff, http.MethodPost, peoplePath(tenant), map[string]any{"emails": []string{"sam-secret"}})
		if strings.Contains(rec.Body.String(), "sam-secret") {
			t.Errorf("the error repeats the address: %s", rec.Body.String())
		}
	})

	t.Run("a person who does not exist", func(t *testing.T) {
		requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodGet, peoplePath(tenant)+"/not-a-uuid", nil), http.StatusBadRequest, apierror.BadRequest)
	})
}

func TestChangeAPerson(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	housing := addTag(t, api, staff, tenant, "Housing")
	transit := addTag(t, api, staff, tenant, "Transit")
	alex := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "Alex", "last_name": "Moreau", "language": "fr",
		"emails":  []string{"alex@example.test"},
		"phones":  []map[string]any{{"number": "709-555-0142", "kind": "mobile"}},
		"tag_ids": []uuid.UUID{housing.Id},
	})

	patch := func(t *testing.T, body any) oapi.Person {
		t.Helper()
		rec := call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), body)
		requireStatus(t, rec, http.StatusOK)
		return decode[oapi.Person](t, rec)
	}

	t.Run("only the fields given change", func(t *testing.T) {
		got := patch(t, map[string]any{"last_name": "Moreau-Example", "language": "unknown"})
		if got.FirstName != "Alex" || got.LastName != "Moreau-Example" || got.Language != oapi.PersonLanguageUnknown ||
			!slices.Equal(got.Emails, alex.Emails) || !slices.Equal(got.Phones, alex.Phones) || len(got.Tags) != 1 {
			t.Errorf("after the change = %+v", got)
		}
		if !got.UpdatedAt.After(alex.UpdatedAt) {
			t.Errorf("updated_at = %v, want later than %v", got.UpdatedAt, alex.UpdatedAt)
		}
	})

	t.Run("lists are replaced whole", func(t *testing.T) {
		got := patch(t, map[string]any{
			"emails":  []string{"new@example.test", "ALEX@example.test"},
			"phones":  []map[string]any{{"number": "613-555-0101", "kind": "home"}},
			"tag_ids": []uuid.UUID{transit.Id, housing.Id},
		})
		if !slices.Equal(got.Emails, []string{"new@example.test", "ALEX@example.test"}) {
			t.Errorf("emails = %v", got.Emails)
		}
		if !slices.Equal(got.Phones, []oapi.Phone{{Number: "+16135550101", Kind: oapi.PhoneKindHome}}) {
			t.Errorf("phones = %v", got.Phones)
		}
		// Tags come back in name order.
		if len(got.Tags) != 2 || got.Tags[0].Name != "Housing" || got.Tags[1].Name != "Transit" {
			t.Errorf("tags = %+v", got.Tags)
		}

		got = patch(t, map[string]any{"emails": []string{}, "tag_ids": []uuid.UUID{}})
		if len(got.Emails) != 0 || len(got.Tags) != 0 || len(got.Phones) != 1 {
			t.Errorf("after emptying = %+v", got)
		}
	})

	t.Run("a person must stay identifiable", func(t *testing.T) {
		rec := call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), map[string]any{
			"first_name": "", "last_name": "", "phones": []any{},
		})
		requireError(t, rec, http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got := getPerson(t, api, staff, tenant, alex.Id); got.FirstName != "Alex" || len(got.Phones) != 1 {
			t.Errorf("a refused change was partly made: %+v", got)
		}
	})

	t.Run("nothing to change", func(t *testing.T) {
		requireError(t, call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), map[string]any{}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
	})

	t.Run("someone who does not exist", func(t *testing.T) {
		requireError(t, call(t, api, staff, http.MethodPatch, personPath(tenant, uuid.New()), map[string]any{"first_name": "Sam"}),
			http.StatusNotFound, apierror.NotFound)
	})
}

func TestHouseholds(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id

	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Moreau", "address": exampleAddress})
	// The same address, typed another way, is the same household.
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Moreau",
		"address": map[string]any{"line1": "100 example street", "city": "St Johns", "region": "NL", "postal_code": "A1A 1A1"}})
	if sam.Household.Id != alex.Household.Id {
		t.Fatal("the same address made two households")
	}
	// Joining by id.
	jo := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo", "last_name": "Moreau", "household_id": alex.Household.Id})
	home := alex.Household.Id

	members := func(t *testing.T, id uuid.UUID) []string {
		t.Helper()
		rec := call(t, api, staff, http.MethodGet, householdPath(tenant, id), nil)
		requireStatus(t, rec, http.StatusOK)
		var names []string
		for _, m := range decode[oapi.HouseholdDetail](t, rec).Members {
			names = append(names, m.FirstName)
		}
		return names
	}
	if got := members(t, home); !slices.Equal(got, []string{"Alex", "Jo", "Sam"}) {
		t.Errorf("members = %v", got)
	}

	move := func(t *testing.T, id uuid.UUID, body any) oapi.Person {
		t.Helper()
		rec := call(t, api, staff, http.MethodPut, personPath(tenant, id)+"/household", body)
		requireStatus(t, rec, http.StatusOK)
		return decode[oapi.Person](t, rec)
	}

	t.Run("one person moves", func(t *testing.T) {
		moved := move(t, jo.Id, map[string]any{"address": map[string]any{"line1": "200 Example Avenue", "line2": "Apt 4", "city": "Montréal", "region": "QC"}})
		if moved.Household == nil || moved.Household.Id == home || *moved.Household.Address.Line2 != "Apt 4" {
			t.Errorf("moved = %+v", moved.Household)
		}
		if got := members(t, home); !slices.Equal(got, []string{"Alex", "Sam"}) {
			t.Errorf("the others = %v", got)
		}
		// And back, by id.
		back := move(t, jo.Id, map[string]any{"household_id": home})
		if back.Household.Id != home {
			t.Error("did not move back")
		}
		// And out of any household.
		if out := move(t, jo.Id, map[string]any{}); out.Household != nil {
			t.Errorf("household = %+v, want none", out.Household)
		}
	})

	t.Run("everyone moves", func(t *testing.T) {
		rec := call(t, api, staff, http.MethodPatch, householdPath(tenant, home), map[string]any{
			"address": map[string]any{"line1": "300 Example Road", "city": "Gander", "region": "NL"},
		})
		requireStatus(t, rec, http.StatusOK)
		h := decode[oapi.HouseholdDetail](t, rec)
		if h.Id != home || h.Address.Line1 != "300 Example Road" || h.Address.PostalCode != nil || len(h.Members) != 2 {
			t.Errorf("household = %+v", h)
		}
		if got := getPerson(t, api, staff, tenant, sam.Id); got.Household.Address.City != "Gander" {
			t.Errorf("Sam's household = %+v", got.Household.Address)
		}
	})

	t.Run("moving onto an address the tenant has joins that household", func(t *testing.T) {
		other := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin", "last_name": "Example",
			"address": map[string]any{"line1": "400 Example Lane", "city": "Ottawa", "region": "ON"}})
		rec := call(t, api, staff, http.MethodPatch, householdPath(tenant, home), map[string]any{
			"address": map[string]any{"line1": "400 EXAMPLE LANE", "city": "ottawa", "region": "on"},
		})
		requireStatus(t, rec, http.StatusOK)
		h := decode[oapi.HouseholdDetail](t, rec)
		if h.Id != other.Household.Id || len(h.Members) != 3 {
			t.Errorf("household = %+v, want Robin's with three members", h)
		}
		if got := getPerson(t, api, staff, tenant, alex.Id); got.Household.Id != other.Household.Id {
			t.Error("Alex did not move into the existing household")
		}
	})

	t.Run("validation and unknown households", func(t *testing.T) {
		requireError(t, call(t, api, staff, http.MethodPut, personPath(tenant, alex.Id)+"/household",
			map[string]any{"address": exampleAddress, "household_id": home}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireError(t, call(t, api, staff, http.MethodPut, personPath(tenant, alex.Id)+"/household",
			map[string]any{"household_id": uuid.New()}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireError(t, call(t, api, staff, http.MethodPatch, householdPath(tenant, home),
			map[string]any{"address": map[string]any{"line1": "1 Example St"}}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		requireError(t, call(t, api, staff, http.MethodGet, householdPath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodPatch, householdPath(tenant, uuid.New()),
			map[string]any{"address": exampleAddress}), http.StatusNotFound, apierror.NotFound)
	})
}

func TestDeleteAndRestoreAPerson(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	housing := addTag(t, api, staff, tenant, "Housing")
	alex := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "Alex", "last_name": "Moreau", "emails": []string{"alex@example.test"},
		"tag_ids": []uuid.UUID{housing.Id}, "address": exampleAddress,
	})
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Moreau", "address": exampleAddress})

	requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNoContent)

	requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, alex.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), map[string]any{"first_name": "X"}),
		http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNotFound, apierror.NotFound)
	if got := listPeople(t, api, staff, tenant, url.Values{}); !slices.Equal(got, []string{"Sam Moreau"}) {
		t.Errorf("list after delete = %v", got)
	}
	if got := search(t, api, staff, tenant, map[string]any{"query": "alex"}); len(got) != 0 {
		t.Errorf("search after delete = %v", got)
	}
	rec := call(t, api, staff, http.MethodGet, householdPath(tenant, sam.Household.Id), nil)
	if h := decode[oapi.HouseholdDetail](t, rec); len(h.Members) != 1 || h.Members[0].Id != sam.Id {
		t.Errorf("household after delete = %+v", h.Members)
	}

	// Undo: everything comes back.
	rec = call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/restore", nil)
	requireStatus(t, rec, http.StatusOK)
	restored := decode[oapi.Person](t, rec)
	if restored.Id != alex.Id || !slices.Equal(restored.Emails, alex.Emails) || len(restored.Tags) != 1 ||
		restored.Household == nil || restored.Household.Id != alex.Household.Id {
		t.Errorf("restored = %+v", restored)
	}
	// Restoring someone who is not deleted, or unknown, is 404.
	requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, alex.Id)+"/restore", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, uuid.New())+"/restore", nil), http.StatusNotFound, apierror.NotFound)

	// Both recorded, with ids only.
	events := eventsAbout(t, tenant, staff, "person")
	if len(events) != 2 || events[0].action != "person.deleted" || events[1].action != "person.restored" {
		t.Fatalf("events = %+v", events)
	}
	for _, e := range events {
		if e.actor != staff.id || e.entity != alex.Id || len(e.metadata) != 0 {
			t.Errorf("event = %+v", e)
		}
	}
}

func TestListAndSearchPeople(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	housing := addTag(t, api, staff, tenant, "Housing")

	for _, body := range []map[string]any{
		{"first_name": "Alex", "last_name": "Moreau", "language": "fr", "emails": []string{"alex.moreau@example.test"}, "tag_ids": []uuid.UUID{housing.Id}},
		{"first_name": "Sam", "last_name": "Okafor", "language": "en", "phones": []map[string]any{{"number": "613-555-0123"}}},
		{"first_name": "Lee", "last_name": "Tremblay", "language": "fr", "tag_ids": []uuid.UUID{housing.Id}},
		{"first_name": "chris", "last_name": "nadeau"},
		{"first_name": "Jamie", "emails": []string{"jamie_100%@example.test"}},
		{"emails": []string{"no.name@example.test"}},
		{"first_name": "Ana", "last_name": "Moreau"},
	} {
		addPerson(t, api, staff, tenant, body)
	}

	t.Run("by last name, then first name, those with none at the end", func(t *testing.T) {
		// Ignoring case; the person with no name sorts before Jamie by
		// first name, both empty last names.
		want := []string{"Alex Moreau", "Ana Moreau", "chris nadeau", "Sam Okafor", "Lee Tremblay", "", "Jamie"}
		for _, limit := range []string{"1", "2", "3", "100"} {
			got := listPeople(t, api, staff, tenant, url.Values{"limit": {limit}})
			if !slices.Equal(got, want) {
				t.Errorf("limit %s: %q, want %q", limit, got, want)
			}
		}
	})

	t.Run("filters", func(t *testing.T) {
		if got := listPeople(t, api, staff, tenant, url.Values{"tag_id": {housing.Id.String()}}); !slices.Equal(got, []string{"Alex Moreau", "Lee Tremblay"}) {
			t.Errorf("tag = %q", got)
		}
		if got := listPeople(t, api, staff, tenant, url.Values{"language": {"en"}}); !slices.Equal(got, []string{"Sam Okafor"}) {
			t.Errorf("en = %q", got)
		}
		if got := listPeople(t, api, staff, tenant, url.Values{"language": {"unknown"}, "limit": {"1"}}); len(got) != 4 {
			t.Errorf("unknown = %q", got)
		}
		requireError(t, call(t, api, staff, http.MethodGet, peoplePath(tenant)+"?language=de", nil), http.StatusBadRequest, apierror.BadRequest)
	})

	t.Run("search", func(t *testing.T) {
		tests := []struct {
			body map[string]any
			want []string
		}{
			{map[string]any{"query": "moreau"}, []string{"Alex Moreau", "Ana Moreau"}},
			{map[string]any{"query": "ALEX MOREAU"}, []string{"Alex Moreau"}},
			{map[string]any{"query": "Moreau Ana"}, []string{"Ana Moreau"}},
			{map[string]any{"query": "example.test"}, []string{"Alex Moreau", "", "Jamie"}},
			{map[string]any{"query": "no.name"}, []string{""}},
			// Wildcards are matched as themselves.
			{map[string]any{"query": "100%"}, []string{"Jamie"}},
			{map[string]any{"query": "%"}, []string{"Jamie"}},
			{map[string]any{"query": "_"}, []string{"Jamie"}},
			// Phone numbers, however they are typed.
			{map[string]any{"query": "(613) 555-01"}, []string{"Sam Okafor"}},
			{map[string]any{"query": "6135550123"}, []string{"Sam Okafor"}},
			{map[string]any{"query": "moreau", "tag_id": housing.Id}, []string{"Alex Moreau"}},
			{map[string]any{"query": "moreau", "language": "unknown", "limit": 1}, []string{"Ana Moreau"}},
			{map[string]any{"query": "nobody"}, []string{}},
		}
		for _, tt := range tests {
			if got := search(t, api, staff, tenant, tt.body); !slices.Equal(got, tt.want) {
				t.Errorf("search %v = %q, want %q", tt.body, got, tt.want)
			}
		}
		for _, body := range []map[string]any{{"query": ""}, {"query": "   "}, {}, {"query": strings.Repeat("x", 201)}} {
			requireError(t, call(t, api, staff, http.MethodPost, peoplePath(tenant)+"/search", body),
				http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
	})

	t.Run("bad pages", func(t *testing.T) {
		requireError(t, call(t, api, staff, http.MethodGet, peoplePath(tenant)+"?cursor=not-a-cursor", nil), http.StatusBadRequest, apierror.InvalidCursor)
		requireError(t, call(t, api, staff, http.MethodGet, peoplePath(tenant)+"?limit=0", nil), http.StatusBadRequest, apierror.BadRequest)
		requireError(t, call(t, api, staff, http.MethodPost, peoplePath(tenant)+"/search", map[string]any{"query": "x", "limit": 101}),
			http.StatusBadRequest, apierror.BadRequest)
		requireError(t, call(t, api, staff, http.MethodPost, peoplePath(tenant)+"/search", map[string]any{"query": "x", "cursor": "%%%"}),
			http.StatusBadRequest, apierror.InvalidCursor)
	})
}

func TestTags(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id

	transit := addTag(t, api, staff, tenant, "Transit")
	housing := addTag(t, api, staff, tenant, " Housing ")
	if housing.Name != "Housing" {
		t.Errorf("name = %q", housing.Name)
	}
	requireError(t, call(t, api, staff, http.MethodPost, tagsPath(tenant), map[string]any{"name": "HOUSING"}), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodPost, tagsPath(tenant), map[string]any{"name": ""}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, staff, http.MethodPost, tagsPath(tenant), map[string]any{"name": strings.Repeat("x", 51)}), http.StatusUnprocessableEntity, apierror.ValidationFailed)

	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "tag_ids": []uuid.UUID{housing.Id, transit.Id}})

	t.Run("listed by name", func(t *testing.T) {
		var names []string
		query := url.Values{"limit": {"1"}}
		for {
			rec := call(t, api, staff, http.MethodGet, tagsPath(tenant)+"?"+query.Encode(), nil)
			requireStatus(t, rec, http.StatusOK)
			page := decode[oapi.TagList](t, rec)
			for _, tag := range page.Data {
				names = append(names, tag.Name)
			}
			if page.Page.NextCursor == nil {
				break
			}
			query.Set("cursor", *page.Page.NextCursor)
		}
		if !slices.Equal(names, []string{"Housing", "Transit"}) {
			t.Errorf("tags = %v", names)
		}
	})

	t.Run("renaming changes it on everyone", func(t *testing.T) {
		requireError(t, call(t, api, staff, http.MethodPatch, tagPath(tenant, housing.Id), map[string]any{"name": "Homes"}),
			http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, admin, http.MethodPatch, tagPath(tenant, housing.Id), map[string]any{"name": "transit"}),
			http.StatusConflict, apierror.Conflict)
		rec := call(t, api, admin, http.MethodPatch, tagPath(tenant, housing.Id), map[string]any{"name": "Homes"})
		requireStatus(t, rec, http.StatusOK)
		if got := getPerson(t, api, staff, tenant, alex.Id); got.Tags[0].Name != "Homes" {
			t.Errorf("tags = %+v", got.Tags)
		}
		// The same name again changes nothing and records nothing.
		requireStatus(t, call(t, api, admin, http.MethodPatch, tagPath(tenant, housing.Id), map[string]any{"name": "Homes"}), http.StatusOK)
	})

	t.Run("deleting takes it off everyone", func(t *testing.T) {
		requireError(t, call(t, api, staff, http.MethodDelete, tagPath(tenant, transit.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireStatus(t, call(t, api, admin, http.MethodDelete, tagPath(tenant, transit.Id), nil), http.StatusNoContent)
		if got := getPerson(t, api, staff, tenant, alex.Id); len(got.Tags) != 1 || got.Tags[0].Id != housing.Id {
			t.Errorf("tags = %+v", got.Tags)
		}
		requireError(t, call(t, api, admin, http.MethodDelete, tagPath(tenant, transit.Id), nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), map[string]any{"tag_ids": []uuid.UUID{transit.Id}}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		// Its name is free again.
		addTag(t, api, staff, tenant, "Transit")
	})

	events := eventsAbout(t, tenant, admin, "tag")
	if len(events) != 2 || events[0].action != "tag.renamed" || events[1].action != "tag.deleted" {
		t.Fatalf("events = %+v", events)
	}
	if events[0].entity != housing.Id || len(events[0].metadata) != 0 || events[0].actor != admin.id {
		t.Errorf("rename event = %+v", events[0])
	}
	if events[1].entity != transit.Id || !sameMetadata(events[1].metadata, map[string]any{"people": float64(1)}) {
		t.Errorf("delete event = %+v", events[1])
	}
}

func TestWhoMayWorkWithPeople(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	tenant := tm.tenant.Id
	tag := addTag(t, api, tm.people["owner"], tenant, "Housing")
	someone := addPerson(t, api, tm.people["owner"], tenant, map[string]any{"first_name": "Alex", "address": exampleAddress})

	type request struct {
		method, path string
		body         any
	}
	reads := []request{
		{http.MethodGet, peoplePath(tenant), nil},
		{http.MethodPost, peoplePath(tenant) + "/search", map[string]any{"query": "alex"}},
		{http.MethodGet, personPath(tenant, someone.Id), nil},
		{http.MethodGet, householdPath(tenant, someone.Household.Id), nil},
		{http.MethodGet, tagsPath(tenant), nil},
	}
	writes := []request{
		{http.MethodPost, peoplePath(tenant), map[string]any{"first_name": "Sam"}},
		{http.MethodPatch, personPath(tenant, someone.Id), map[string]any{"last_name": "Example"}},
		{http.MethodPut, personPath(tenant, someone.Id) + "/household", map[string]any{"address": exampleAddress}},
		{http.MethodPatch, householdPath(tenant, someone.Household.Id), map[string]any{"address": exampleAddress}},
		{http.MethodPost, tagsPath(tenant), map[string]any{"name": "Transit"}},
	}

	for _, role := range []string{"owner", "admin", "staff"} {
		for _, r := range append(append([]request{}, reads...), writes...) {
			if r.path == tagsPath(tenant) && r.method == http.MethodPost {
				// Tag names are unique: one each.
				r.body = map[string]any{"name": "Transit " + role}
			}
			if rec := call(t, api, tm.people[role], r.method, r.path, r.body); rec.Code >= 400 {
				t.Errorf("%s %s %s = %d (%s)", role, r.method, r.path, rec.Code, rec.Body.String())
			}
		}
	}

	// Volunteers see no people until lists exist, and the refusal comes
	// before anything in the request is looked at.
	volunteer := tm.people["volunteer"]
	for _, r := range append(append([]request{}, reads...), writes...) {
		requireError(t, call(t, api, volunteer, r.method, r.path, r.body), http.StatusForbidden, apierror.PermissionDenied)
	}
	requireError(t, call(t, api, volunteer, http.MethodPost, peoplePath(tenant), map[string]any{}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, peoplePath(tenant)+"?limit=0", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodDelete, personPath(tenant, someone.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPost, personPath(tenant, someone.Id)+"/restore", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodDelete, tagPath(tenant, tag.Id), nil), http.StatusForbidden, apierror.PermissionDenied)

	// Staff, admins and owners may delete and restore.
	for _, role := range []string{"staff", "admin", "owner"} {
		requireStatus(t, call(t, api, tm.people[role], http.MethodDelete, personPath(tenant, someone.Id), nil), http.StatusNoContent)
		requireStatus(t, call(t, api, tm.people[role], http.MethodPost, personPath(tenant, someone.Id)+"/restore", nil), http.StatusOK)
	}

	// Someone outside the tenant gets 404 for all of it.
	stranger := newPerson(t, api)
	for _, r := range append(append([]request{}, reads...), writes...) {
		requireError(t, call(t, api, stranger, r.method, r.path, r.body), http.StatusNotFound, apierror.NotFound)
	}
}

func TestPeopleAreThisTenantsOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	office := newTeam(t, api)
	owner := office.people["owner"]
	campaign := createTenant(t, api, owner, "Example Campaign")

	// The same owner in both tenants, with a person, a household and a
	// tag in the office.
	tag := addTag(t, api, owner, office.tenant.Id, "Housing")
	alex := addPerson(t, api, owner, office.tenant.Id, map[string]any{
		"first_name": "Alex", "emails": []string{"alex@example.test"}, "tag_ids": []uuid.UUID{tag.Id}, "address": exampleAddress,
	})
	other := campaign.Id

	for _, r := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, personPath(other, alex.Id), nil},
		{http.MethodPatch, personPath(other, alex.Id), map[string]any{"first_name": "Changed"}},
		{http.MethodDelete, personPath(other, alex.Id), nil},
		{http.MethodPost, personPath(other, alex.Id) + "/restore", nil},
		{http.MethodPut, personPath(other, alex.Id) + "/household", map[string]any{}},
		{http.MethodGet, householdPath(other, alex.Household.Id), nil},
		{http.MethodPatch, householdPath(other, alex.Household.Id), map[string]any{"address": exampleAddress}},
		{http.MethodPatch, tagPath(other, tag.Id), map[string]any{"name": "Changed"}},
		{http.MethodDelete, tagPath(other, tag.Id), nil},
	} {
		requireError(t, call(t, api, owner, r.method, r.path, r.body), http.StatusNotFound, apierror.NotFound)
	}

	// The campaign cannot point at the office's household or tag.
	requireError(t, call(t, api, owner, http.MethodPost, peoplePath(other), map[string]any{"first_name": "Sam", "household_id": alex.Household.Id}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, owner, http.MethodPost, peoplePath(other), map[string]any{"first_name": "Sam", "tag_ids": []uuid.UUID{tag.Id}}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// The same address in the campaign is the campaign's own household,
	// and nothing of the office shows in its lists or searches.
	sam := addPerson(t, api, owner, other, map[string]any{"first_name": "Sam", "emails": []string{"alex@example.test"}, "address": exampleAddress})
	if sam.Household.Id == alex.Household.Id {
		t.Error("two tenants share a household")
	}
	if got := listPeople(t, api, owner, other, url.Values{}); !slices.Equal(got, []string{"Sam"}) {
		t.Errorf("campaign list = %v", got)
	}
	if got := search(t, api, owner, other, map[string]any{"query": "alex"}); !slices.Equal(got, []string{"Sam"}) {
		t.Errorf("campaign search = %v", got)
	}
	rec := call(t, api, owner, http.MethodGet, householdPath(other, sam.Household.Id), nil)
	if h := decode[oapi.HouseholdDetail](t, rec); len(h.Members) != 1 || h.Members[0].Id != sam.Id {
		t.Errorf("campaign household = %+v", h.Members)
	}
	rec = call(t, api, owner, http.MethodGet, tagsPath(other), nil)
	if tags := decode[oapi.TagList](t, rec); len(tags.Data) != 0 {
		t.Errorf("campaign tags = %+v", tags.Data)
	}
	if got := getPerson(t, api, owner, office.tenant.Id, alex.Id); got.FirstName != "Alex" {
		t.Errorf("the office's person changed: %+v", got)
	}
}
