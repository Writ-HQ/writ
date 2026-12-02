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
