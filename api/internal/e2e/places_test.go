package e2e

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// seedRiding adds a made-up federal set with one riding, removed when the
// test ends.
func seedRiding(t *testing.T) (setID, districtID uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO district_sets (level, name_en, name_fr, effective_on, source, licence)
		VALUES ('federal', 'Example boundaries', 'Limites exemples', '2025-04-28', 'https://example.test/boundaries', 'Example licence') RETURNING id`).Scan(&setID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO electoral_districts (set_id, code, name_en, name_fr, area)
		VALUES ($1, '99001', 'Lakeview', 'Circonscription de Lakeview',
		postgis.ST_Multi(postgis.ST_GeomFromText('POLYGON((-76 45, -75 45, -75 46, -76 46, -76 45))', 4326))) RETURNING id`, setID).Scan(&districtID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		for _, sql := range []string{"DELETE FROM tenant_ridings", "DELETE FROM electoral_districts", "DELETE FROM district_sets"} {
			if _, err := db.Superuser.Exec(ctx, sql); err != nil {
				t.Error(err)
			}
		}
	})
	return setID, districtID
}

func TestPlaces(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	base := "/v1/tenants/" + tenant.String()
	setID, districtID := seedRiding(t)

	t.Run("district sets and ridings", func(t *testing.T) {
		rec := call(t, api, staff, http.MethodGet, base+"/district-sets", nil)
		requireStatus(t, rec, http.StatusOK)
		sets := decode[struct{ Data []oapi.DistrictSet }](t, rec).Data
		if len(sets) != 1 || sets[0].Id != setID || sets[0].Districts != 1 || sets[0].Province != nil || sets[0].Level != oapi.DistrictsFederal {
			t.Fatalf("sets = %+v", sets)
		}
		rec = call(t, api, staff, http.MethodGet, base+"/district-sets/"+setID.String()+"/districts?q=lakeview", nil)
		requireStatus(t, rec, http.StatusOK)
		if ds := decode[struct{ Data []oapi.District }](t, rec).Data; len(ds) != 1 || ds[0].Id != districtID {
			t.Errorf("ridings matching lakeview = %+v", ds)
		}
		rec = call(t, api, staff, http.MethodGet, base+"/district-sets/"+setID.String()+"/districts?q=nowhere", nil)
		requireStatus(t, rec, http.StatusOK)
		if ds := decode[struct{ Data []oapi.District }](t, rec).Data; len(ds) != 0 {
			t.Errorf("ridings matching nowhere = %+v", ds)
		}
		requireError(t, call(t, api, staff, http.MethodGet, base+"/district-sets/"+uuid.NewString()+"/districts", nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, volunteer, http.MethodGet, base+"/district-sets", nil), http.StatusForbidden, apierror.PermissionDenied)
	})

	t.Run("the workspace's riding", func(t *testing.T) {
		rec := call(t, api, volunteer, http.MethodGet, base+"/riding", nil)
		requireStatus(t, rec, http.StatusOK)
		if r := decode[oapi.RidingSetting](t, rec); r.Riding != nil {
			t.Fatalf("riding before any is chosen = %+v", r.Riding)
		}
		requireError(t, call(t, api, staff, http.MethodPut, base+"/riding", map[string]any{"district_id": districtID}), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, admin, http.MethodPut, base+"/riding", map[string]any{"district_id": uuid.New()}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		rec = call(t, api, admin, http.MethodPut, base+"/riding", map[string]any{"district_id": districtID})
		requireStatus(t, rec, http.StatusOK)
		if r := decode[oapi.RidingSetting](t, rec); r.Riding == nil || r.Riding.Id != districtID || r.Riding.NameFr != "Circonscription de Lakeview" || r.Riding.Set.Id != setID {
			t.Fatalf("chosen riding = %+v", r.Riding)
		}
		rec = call(t, api, staff, http.MethodGet, base+"/riding", nil)
		requireStatus(t, rec, http.StatusOK)
		if r := decode[oapi.RidingSetting](t, rec); r.Riding == nil || r.Riding.Id != districtID {
			t.Errorf("riding read back = %+v", r.Riding)
		}
		requireAudited(t, tenant, "riding.chosen")
		requireStatus(t, call(t, api, owner, http.MethodDelete, base+"/riding", nil), http.StatusNoContent)
		requireStatus(t, call(t, api, owner, http.MethodDelete, base+"/riding", nil), http.StatusNoContent)
		requireAudited(t, tenant, "riding.cleared")
		rec = call(t, api, staff, http.MethodGet, base+"/riding", nil)
		requireStatus(t, rec, http.StatusOK)
		if r := decode[oapi.RidingSetting](t, rec); r.Riding != nil {
			t.Errorf("riding after clearing = %+v", r.Riding)
		}
	})

	t.Run("a household's place", func(t *testing.T) {
		p := addPerson(t, api, staff, tenant, map[string]any{
			"first_name": "Alex", "address": map[string]any{"line1": "1 Example St", "city": "Exampleton", "region": "ON", "postal_code": "K9Z 1A1"},
		})
		if p.Household == nil {
			t.Fatal("no household")
		}
		path := base + "/households/" + p.Household.Id.String() + "/place"
		rec := call(t, api, staff, http.MethodGet, path, nil)
		requireStatus(t, rec, http.StatusOK)
		if place := decode[oapi.HouseholdPlace](t, rec); place.Accuracy != oapi.PlacePending || len(place.Districts) != 0 || place.PlacedAt != nil {
			t.Errorf("place before the job = %+v", place)
		}
		requireError(t, call(t, api, volunteer, http.MethodGet, path, nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, staff, http.MethodGet, base+"/households/"+uuid.NewString()+"/place", nil), http.StatusNotFound, apierror.NotFound)

		// Another workspace cannot ask about it.
		other := newTeam(t, api)
		requireError(t, call(t, api, other.people["staff"], http.MethodGet, "/v1/tenants/"+other.tenant.Id.String()+"/households/"+p.Household.Id.String()+"/place", nil),
			http.StatusNotFound, apierror.NotFound)
	})
}

// requireAudited fails unless the tenant's audit log has the action.
func requireAudited(t *testing.T, tenantID uuid.UUID, action string) {
	t.Helper()
	var n int
	if err := db.Superuser.QueryRow(t.Context(), "SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = $2", tenantID, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Errorf("no %s in the audit log", action)
	}
}
