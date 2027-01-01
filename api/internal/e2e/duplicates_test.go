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

func duplicatesOf(t *testing.T, api http.Handler, as person, tenantID, personID uuid.UUID) map[uuid.UUID][]oapi.DuplicateReason {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, personPath(tenantID, personID)+"/duplicates", nil)
	requireStatus(t, rec, http.StatusOK)
	out := map[uuid.UUID][]oapi.DuplicateReason{}
	for _, d := range decode[oapi.DuplicateList](t, rec).Data {
		out[d.Person.Id] = d.Reasons
	}
	return out
}

func TestDuplicatesAndMerging(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id
	housing := addTag(t, api, staff, tenant, "Housing")
	transit := addTag(t, api, staff, tenant, "Transit")
	ward := addField(t, api, admin, tenant, map[string]any{"label": "Ward", "kind": "text"})
	school := addField(t, api, admin, tenant, map[string]any{"label": "School", "kind": "text"})
	address := map[string]any{"line1": "1 Example St", "city": "Ottawa", "region": "ON"}

	keep := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "Alex", "last_name": "Moreau", "emails": []string{"alex@example.test"},
		"phones": []map[string]any{{"number": "613-555-0101", "kind": "mobile"}}, "tag_ids": []uuid.UUID{housing.Id},
		"fields": map[string]any{ward.Id.String(): "Ward 7"}, "address": address,
	})
	dup := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "alex", "last_name": "MOREAU", "language": "fr", "emails": []string{"ALEX@example.test", "alex.m@example.test"},
		"phones": []map[string]any{{"number": "613-555-0102"}}, "tag_ids": []uuid.UUID{transit.Id, housing.Id},
		"fields": map[string]any{ward.Id.String(): "Ward 8", school.Id.String(): "Example School"}, "address": address,
	})
	samePhone := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "phones": []map[string]any{{"number": "+1 613 555 0101"}}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Lee", "emails": []string{"lee@example.test"}})
	recordConsent(t, api, staff, tenant, dup.Id, map[string]any{"channel": "sms", "status": "opted_out", "source": "phone_call"})
	dupCase := openCase(t, api, staff, tenant, map[string]any{"person_id": dup.Id, "summary": "Passport renewal"})

	t.Run("suggestions say why", func(t *testing.T) {
		got := duplicatesOf(t, api, staff, tenant, keep.Id)
		if len(got) != 2 {
			t.Fatalf("suggestions = %v, want the duplicate and Sam", got)
		}
		if r := got[dup.Id]; !slices.Equal(r, []oapi.DuplicateReason{oapi.DuplicateReasonEmail, oapi.DuplicateReasonName, oapi.DuplicateReasonHousehold}) {
			t.Errorf("the duplicate's reasons = %v", r)
		}
		if r := got[samePhone.Id]; !slices.Equal(r, []oapi.DuplicateReason{oapi.DuplicateReasonPhone}) {
			t.Errorf("Sam's reasons = %v", r)
		}
	})

	// Sam has no address and the others share one.
	t.Run("suggestions for someone with no household", func(t *testing.T) {
		got := duplicatesOf(t, api, staff, tenant, samePhone.Id)
		if r := got[keep.Id]; len(got) != 1 || !slices.Equal(r, []oapi.DuplicateReason{oapi.DuplicateReasonPhone}) {
			t.Errorf("suggestions = %v, want Alex by phone only", got)
		}
	})

	t.Run("merging", func(t *testing.T) {
		rec := call(t, api, staff, http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": dup.Id})
		requireStatus(t, rec, http.StatusOK)
		got := decode[oapi.Person](t, rec)
		if got.FirstName != "Alex" || got.LastName != "Moreau" || got.Language != oapi.PersonLanguageFr {
			t.Errorf("names and language = %+v", got)
		}
		if !slices.Equal(got.Emails, []string{"alex@example.test", "alex.m@example.test"}) {
			t.Errorf("emails = %v", got.Emails)
		}
		if len(got.Phones) != 2 || got.Phones[0].Number != "+16135550101" || got.Phones[1].Number != "+16135550102" {
			t.Errorf("phones = %v", got.Phones)
		}
		if len(got.Tags) != 2 {
			t.Errorf("tags = %+v", got.Tags)
		}
		// The person kept keeps their own value; the duplicate fills blanks.
		if got.Fields[ward.Id.String()] != "Ward 7" || got.Fields[school.Id.String()] != "Example School" {
			t.Errorf("fields = %v", got.Fields)
		}
		if got.Consent.Sms != oapi.OptedOut {
			t.Errorf("consent = %+v", got.Consent)
		}
		// The duplicate's case is now the kept person's, and its history says so.
		if c := getCase(t, api, staff, tenant, dupCase.Id); c.Person.Id != keep.Id || c.Person.Deleted {
			t.Errorf("case person = %+v", c.Person)
		}
		rec = call(t, api, staff, http.MethodGet, casePath(tenant, dupCase.Id)+"/history", nil)
		requireStatus(t, rec, http.StatusOK)
		history := decode[oapi.CaseEventList](t, rec).Data
		if history[0].Action != oapi.Changed || history[0].Changes["person_id"].To != keep.Id.String() {
			t.Errorf("history = %+v", history[0])
		}
		// The duplicate is gone for good.
		requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, dup.Id), nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, dup.Id)+"/restore", nil), http.StatusConflict, apierror.Conflict)
		if _, ok := duplicatesOf(t, api, staff, tenant, keep.Id)[dup.Id]; ok {
			t.Error("the merged duplicate is still suggested")
		}

		events := eventsAbout(t, tenant, staff, "person")
		if len(events) != 1 || events[0].action != "person.merged" || events[0].entity != keep.Id ||
			!sameMetadata(events[0].metadata, map[string]any{"merged": dup.Id.String()}) {
			t.Errorf("audit events = %+v", events)
		}
	})

	t.Run("refused merges change nothing", func(t *testing.T) {
		many := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Many", "emails": []string{
			"m1@example.test", "m2@example.test", "m3@example.test", "m4@example.test"}})
		requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": many.Id}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if got := getPerson(t, api, staff, tenant, many.Id); len(got.Emails) != 4 {
			t.Errorf("the refused duplicate changed: %+v", got)
		}
		if got := getPerson(t, api, staff, tenant, keep.Id); len(got.Emails) != 2 {
			t.Errorf("the refused keeper changed: %+v", got)
		}
		for _, body := range []map[string]any{{"duplicate_id": keep.Id}, {"duplicate_id": uuid.New()}, {}} {
			requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, keep.Id)+"/merge", body),
				http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, uuid.New())+"/merge", map[string]any{"duplicate_id": many.Id}),
			http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, tm.people["volunteer"], http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": many.Id}),
			http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, tm.people["volunteer"], http.MethodGet, personPath(tenant, keep.Id)+"/duplicates", nil),
			http.StatusForbidden, apierror.PermissionDenied)

		// Not across tenants.
		owner := tm.people["owner"]
		campaign := createTenant(t, api, owner, "Example Campaign")
		other := addPerson(t, api, owner, campaign.Id, map[string]any{"first_name": "Alex", "last_name": "Moreau", "emails": []string{"alex@example.test"}})
		requireError(t, call(t, api, owner, http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": other.Id}),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if _, ok := duplicatesOf(t, api, owner, tenant, keep.Id)[other.Id]; ok {
			t.Error("a person of another tenant is suggested")
		}
	})
}
