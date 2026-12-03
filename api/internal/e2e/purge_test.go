package e2e

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

func TestErasingAPersonThroughThePurgeTool(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id
	address := map[string]any{"line1": "1 Example St", "city": "Ottawa", "region": "ON"}

	keep := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "Alex", "last_name": "Moreau", "emails": []string{"alex@example.test"}, "address": address,
	})
	dup := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "Alex", "last_name": "Moreau", "emails": []string{"alex.m@example.test"}, "address": address,
	})
	neighbour := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "address": address})
	openCase(t, api, staff, tenant, map[string]any{"person_id": dup.Id, "summary": "Passport renewal"})
	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)
	rec := uploadCSV(t, api, admin, tenant, "First name,Email\nRiley,riley@example.test\n")
	requireStatus(t, rec, http.StatusCreated)
	imp := decode[oapi.Import](t, rec)

	erased, err := purge.Erase(t.Context(), db.Owner, tenant, keep.Id, "Ticket 12")
	if err != nil {
		t.Fatal(err)
	}
	if erased.People != 2 || erased.Cases != 1 || erased.Imports != 1 {
		t.Errorf("erased = %+v", erased)
	}

	// Gone, and gone for good: no restore.
	for _, id := range []uuid.UUID{keep.Id, dup.Id} {
		requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, id), nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodPost, personPath(tenant, id)+"/restore", nil), http.StatusNotFound, apierror.NotFound)
	}
	// The neighbour keeps the household.
	if p := getPerson(t, api, staff, tenant, neighbour.Id); p.Household == nil {
		t.Error("the neighbour lost the household")
	}
	// The upload can no longer be used.
	rec = call(t, api, admin, http.MethodGet, importPath(tenant, imp.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Import](t, rec); got.Status != oapi.ImportStatusExpired {
		t.Errorf("import status = %s, want expired", got.Status)
	}
	requireError(t, call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/commit", nil), http.StatusConflict, apierror.Conflict)
	// The audit log says that someone was erased, by id, and why.
	found := false
	for _, a := range auditActions(t, tenant, tm.people["owner"]) {
		if strings.HasPrefix(a, "person.erased by "+uuid.Nil.String()) {
			found = strings.Contains(a, `"reason": "Ticket 12"`) && !strings.Contains(a, "Alex")
		}
	}
	if !found {
		t.Error("no person.erased audit event with the reason")
	}

	// The application's own database role cannot do any of this.
	if _, err := purge.Erase(t.Context(), db.App, tenant, neighbour.Id, "Ticket 13"); err == nil || errors.Is(err, purge.ErrNoSuchPerson) {
		t.Errorf("erasing as writ_app = %v", err)
	}
	getPerson(t, api, staff, tenant, neighbour.Id)
}

// checkCSV uploads a file with a first name and an email column and
// checks it.
func checkCSV(t *testing.T, api *testAPI, as person, tenant uuid.UUID, file string) oapi.Import {
	t.Helper()
	rec := uploadCSV(t, api, as, tenant, file)
	requireStatus(t, rec, http.StatusCreated)
	id := decode[oapi.Import](t, rec).Id
	rec = call(t, api, as, http.MethodPost, importPath(tenant, id)+"/check", map[string]any{
		"mapping": []map[string]any{{"column": 0, "target": "first_name"}, {"column": 1, "target": "email"}, {"column": 2, "target": "phone"}},
		"options": map[string]any{"on_duplicate": "skip"},
	})
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Import](t, rec)
}

func TestErasedPeopleAreNotImportedAgain(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	other := newTeam(t, api)
	staff, admin := tm.people["staff"], tm.people["admin"]
	tenant := tm.tenant.Id
	startWorker(t)

	alex := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "Alex", "emails": []string{"Alex@Example.test"}, "phones": []map[string]any{{"number": "613-555-0142"}},
	})
	erased, err := purge.Erase(t.Context(), db.Owner, tenant, alex.Id, "Ticket 21")
	if err != nil {
		t.Fatal(err)
	}
	if erased.People != 1 || erased.Fingerprints != 2 {
		t.Errorf("erased = %+v", erased)
	}

	// The same spreadsheet, with Alex in it twice: by address (in another
	// case) and by number alone.
	const sheet = "First name,Email,Phone\n" +
		"Alex,ALEX@example.test,\n" +
		"A.,,613-555-0142\n" +
		"Riley,riley@example.test,\n"
	imp := checkCSV(t, api, admin, tenant, sheet)
	c := imp.Check
	if c == nil || c.Erased != 2 || c.Ok != 1 || c.Duplicates != 0 || len(c.Preview) != 1 || c.Preview[0].FirstName != "Riley" {
		t.Fatalf("check = %+v", c)
	}
	requireStatus(t, call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/commit", nil), http.StatusAccepted)
	done := waitForImport(t, api, admin, tenant, imp.Id)
	if done.Status != oapi.ImportStatusCommitted || *done.CreatedCount != 1 || *done.SkippedCount != 2 {
		t.Fatalf("committed = %+v", done)
	}
	if got := search(t, api, staff, tenant, map[string]any{"query": "alex@example"}); len(got) != 0 {
		t.Errorf("Alex was imported again: %v", got)
	}
	for _, e := range eventsAbout(t, tenant, admin, "import") {
		if e.action == "import.committed" && !sameMetadata(e.metadata, map[string]any{"created": float64(1), "skipped": float64(2), "erased": float64(2)}) {
			t.Errorf("commit event = %+v", e)
		}
	}

	// Another tenant's import is not affected.
	c = checkCSV(t, api, other.people["owner"], other.tenant.Id, sheet).Check
	if c == nil || c.Erased != 0 || c.Ok != 3 {
		t.Errorf("other tenant's check = %+v", c)
	}

	// Someone added again by hand (their own new request) is known again:
	// a row with their address is a duplicate, not erased. The row with
	// only their old number is still skipped.
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "emails": []string{"alex@example.test"}})
	c = checkCSV(t, api, admin, tenant, sheet).Check
	if c == nil || c.Erased != 1 || c.Ok != 2 || c.Duplicates != 2 { // Alex, and Riley from the first import
		t.Errorf("check with Alex known again = %+v", c)
	}
}
