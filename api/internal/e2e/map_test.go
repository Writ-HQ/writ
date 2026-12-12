package e2e

import (
	"crypto/sha256"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/geo"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// placeHousehold puts a household's point where the geo job would have,
// without reference data.
func placeHousehold(t *testing.T, tenantID, householdID uuid.UUID, lon, lat float64, accuracy string) {
	t.Helper()
	hash := sha256.Sum256([]byte(householdID.String()))
	if _, err := db.Superuser.Exec(t.Context(), `INSERT INTO household_points (tenant_id, household_id, point, accuracy, address_hash)
		VALUES ($1, $2, postgis.ST_SetSRID(postgis.ST_MakePoint($3, $4), 4326), $5, $6)`, tenantID, householdID, lon, lat, accuracy, hash[:]); err != nil {
		t.Fatal(err)
	}
}

func address(line1, postal string) map[string]any {
	return map[string]any{"line1": line1, "city": "Lakeview", "region": "ON", "postal_code": postal}
}

func TestMap(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, volunteer := tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	base := "/v1/tenants/" + tenant.String()
	setID, districtID := seedRiding(t)

	volunteers := addTag(t, api, staff, tenant, "Volunteer")
	// Two people in one household, one in another, and one whose
	// household Writ placed only by its postal area.
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Tremblay", "tag_ids": []uuid.UUID{volunteers.Id}, "address": address("1 Example St", "K9Z 1A1")})
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Tremblay", "address": address("1 Example St", "K9Z 1A1")})
	jo := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo", "last_name": "Roy", "address": address("80 Sample Ave", "K9Z 2B2")})
	rural := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Lee", "address": address("RR 2", "K9Z 3C3")})
	if alex.Household == nil || sam.Household == nil || alex.Household.Id != sam.Household.Id {
		t.Fatalf("Alex and Sam should share a household: %+v, %+v", alex.Household, sam.Household)
	}
	placeHousehold(t, tenant, alex.Household.Id, -75.70, 45.42, "address")
	placeHousehold(t, tenant, jo.Household.Id, -75.20, 45.80, "street")
	placeHousehold(t, tenant, rural.Household.Id, -75.50, 45.50, "postal_area")

	cells := func(as person, body map[string]any) oapi.MapCells {
		t.Helper()
		rec := call(t, api, as, http.MethodPost, base+"/map/cells", body)
		requireStatus(t, rec, http.StatusOK)
		return decode[oapi.MapCells](t, rec)
	}
	box := func(layer string, zoom int, extra map[string]any) map[string]any {
		b := map[string]any{"west": -76, "south": 45, "east": -75, "north": 46, "zoom": zoom, "layer": layer}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	totals := func(m oapi.MapCells) (households, people int) {
		for _, c := range m.Cells {
			households += c.Households
			people += c.People
		}
		return
	}

	t.Run("people, counted in cells", func(t *testing.T) {
		m := cells(staff, box("people", 8, nil))
		if h, p := totals(m); h != 2 || p != 3 || len(m.Households) != 0 || m.Truncated {
			t.Fatalf("cells = %+v: %d households, %d people; want 2 and 3 (the postal area's left out)", m, h, p)
		}
		if m.Grid != geo.GridFor(8) {
			t.Errorf("grid = %v, want %v", m.Grid, geo.GridFor(8))
		}
		for _, c := range m.Cells {
			// A cell is shown at its centre, never at a household's point.
			x, y := math.Floor(c.Lon/m.Grid), math.Floor(c.Lat/m.Grid)
			if math.Abs(c.Lon-(x+0.5)*m.Grid) > 1e-9 || math.Abs(c.Lat-(y+0.5)*m.Grid) > 1e-9 {
				t.Errorf("cell at %v, %v is not a cell's centre", c.Lon, c.Lat)
			}
		}
		// A box away from them holds no one.
		if m := cells(staff, map[string]any{"west": -80, "south": 43, "east": -79, "north": 44, "zoom": 8, "layer": "people"}); len(m.Cells) != 0 {
			t.Errorf("an empty box = %+v", m.Cells)
		}
	})

	t.Run("the list filter counts as a list does", func(t *testing.T) {
		m := cells(staff, box("people", 8, map[string]any{"people": map[string]any{"tag_ids": []uuid.UUID{volunteers.Id}}}))
		if h, p := totals(m); h != 1 || p != 1 {
			t.Errorf("tagged Volunteer: %d households, %d people; want 1 and 1", h, p)
		}
		m = cells(staff, box("people", 8, map[string]any{"people": map[string]any{"district_id": districtID}}))
		if h, p := totals(m); h != 0 || p != 0 {
			// No one was placed in a riding by the job here.
			t.Errorf("in a riding no one was placed in: %d, %d", h, p)
		}
		rec := call(t, api, staff, http.MethodPost, base+"/map/cells", box("people", 8, map[string]any{"people": map[string]any{"tag_ids": []uuid.UUID{uuid.New()}}}))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("an unknown tag = %d %s", rec.Code, rec.Body)
		}
		if e := decode[oapi.Error](t, rec); e.Code != apierror.ValidationFailed || e.Details == nil || len(*e.Details) != 1 || (*e.Details)[0].Field == nil || *(*e.Details)[0].Field != "people.tag_ids" {
			t.Errorf("an unknown tag: details %+v", e.Details)
		}
	})

	t.Run("households and their people up close", func(t *testing.T) {
		m := cells(staff, map[string]any{"west": -75.71, "south": 45.41, "east": -75.69, "north": 45.43, "zoom": geo.DetailZoom, "layer": "people"})
		if m.Grid != 0 || len(m.Cells) != 0 || len(m.Households) != 1 {
			t.Fatalf("up close = %+v", m)
		}
		h := m.Households[0]
		if h.Id != alex.Household.Id || h.Lon != -75.70 || h.Lat != 45.42 || len(h.People) != 2 ||
			h.People[0].Name != "Alex Tremblay" || h.People[1].Name != "Sam Tremblay" || h.People[0].Id != alex.Id {
			t.Errorf("household = %+v", h)
		}
	})

	t.Run("a cell of five households sits where its people are", func(t *testing.T) {
		// One cell at zoom 8 (-75.41 to -75.23, 45.53 to 45.70), away from
		// everyone else.
		busy := map[string]any{"west": -75.40, "south": 45.54, "east": -75.24, "north": 45.69, "zoom": 8, "layer": "people"}
		points := [][2]float64{{-75.30, 45.58}, {-75.29, 45.59}, {-75.28, 45.60}, {-75.27, 45.61}, {-75.26, 45.62}}
		var lon, lat float64
		for i, pt := range points {
			p := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Neighbour", "last_name": strconv.Itoa(i), "address": address(strconv.Itoa(100+i)+" Busy St", "K9Z 4E4")})
			placeHousehold(t, tenant, p.Household.Id, pt[0], pt[1], "address")
			lon, lat = lon+pt[0], lat+pt[1]
			m := cells(staff, busy)
			if len(m.Cells) != 1 || m.Cells[0].Households != i+1 {
				t.Fatalf("after %d households: %+v", i+1, m.Cells)
			}
			c := m.Cells[0]
			centre := c.Lon == (math.Floor(c.Lon/m.Grid)+0.5)*m.Grid && c.Lat == (math.Floor(c.Lat/m.Grid)+0.5)*m.Grid
			if i+1 < geo.MeanHouseholds && !centre {
				t.Errorf("%d households: cell at %v, %v, not its centre", i+1, c.Lon, c.Lat)
			}
			if i+1 == geo.MeanHouseholds {
				n := float64(len(points))
				if math.Abs(c.Lon-lon/n) > 1e-9 || math.Abs(c.Lat-lat/n) > 1e-9 {
					t.Errorf("%d households: cell at %v, %v; want their average %v, %v", i+1, c.Lon, c.Lat, lon/n, lat/n)
				}
			}
		}
	})

	t.Run("people with open cases", func(t *testing.T) {
		if m := cells(staff, box("cases", 8, nil)); len(m.Cells) != 0 {
			t.Fatalf("before any case: %+v", m.Cells)
		}
		c := openCase(t, api, staff, tenant, map[string]any{"person_id": jo.Id, "summary": "Passport"})
		openCase(t, api, staff, tenant, map[string]any{"person_id": rural.Id, "summary": "Benefits"})
		m := cells(staff, box("cases", 8, nil))
		if h, p := totals(m); h != 1 || p != 1 {
			t.Errorf("open cases: %d households, %d people; want Jo's", h, p)
		}
		if m := cells(staff, box("cases", 8, map[string]any{"cases": map[string]any{"status": "waiting"}})); len(m.Cells) != 0 {
			t.Errorf("waiting cases: %+v", m.Cells)
		}
		requireStatus(t, call(t, api, staff, http.MethodPatch, casePath(tenant, c.Id), map[string]any{"status": "closed"}), http.StatusOK)
		if m := cells(staff, box("cases", 8, nil)); len(m.Cells) != 0 {
			t.Errorf("after closing Jo's case: %+v", m.Cells)
		}
	})

	t.Run("refused", func(t *testing.T) {
		requireError(t, call(t, api, volunteer, http.MethodPost, base+"/map/cells", box("people", 8, nil)), http.StatusForbidden, apierror.PermissionDenied)
		for name, body := range map[string]map[string]any{
			"west east of east": {"west": -75, "south": 45, "east": -76, "north": 46, "zoom": 8, "layer": "people"},
			"zoom too deep":     box("people", 23, nil),
			"no such layer":     box("donors", 8, nil),
		} {
			rec := call(t, api, staff, http.MethodPost, base+"/map/cells", body)
			if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
				t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
			}
		}
		// Another workspace sees none of these people.
		other := newTeam(t, api)
		rec := call(t, api, other.people["staff"], http.MethodPost, "/v1/tenants/"+other.tenant.Id.String()+"/map/cells", box("people", 8, nil))
		requireStatus(t, rec, http.StatusOK)
		if m := decode[oapi.MapCells](t, rec); len(m.Cells) != 0 {
			t.Errorf("another workspace's map = %+v", m.Cells)
		}
	})

	t.Run("a riding's outline and the riding at a point", func(t *testing.T) {
		rec := call(t, api, staff, http.MethodGet, base+"/districts/"+districtID.String()+"/shape?zoom=8", nil)
		requireStatus(t, rec, http.StatusOK)
		shape := decode[oapi.DistrictShape](t, rec)
		if shape.Id != districtID || shape.Type != oapi.ShapeMultiPolygon || len(shape.Coordinates) != 1 || len(shape.Coordinates[0][0]) != 5 {
			t.Errorf("shape = %+v", shape)
		}
		requireError(t, call(t, api, staff, http.MethodGet, base+"/districts/"+districtID.String()+"/shape?zoom=20", nil), http.StatusBadRequest, apierror.BadRequest)
		requireError(t, call(t, api, staff, http.MethodGet, base+"/districts/"+uuid.NewString()+"/shape?zoom=8", nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, volunteer, http.MethodGet, base+"/districts/"+districtID.String()+"/shape?zoom=8", nil), http.StatusForbidden, apierror.PermissionDenied)

		at := func(lon, lat string) string {
			return base + "/district-sets/" + setID.String() + "/district-at?" + url.Values{"lon": {lon}, "lat": {lat}}.Encode()
		}
		rec = call(t, api, staff, http.MethodGet, at("-75.5", "45.5"), nil)
		requireStatus(t, rec, http.StatusOK)
		if d := decode[oapi.District](t, rec); d.Id != districtID || d.NameEn != "Lakeview" {
			t.Errorf("riding at a point = %+v", d)
		}
		requireError(t, call(t, api, staff, http.MethodGet, at("-79", "43"), nil), http.StatusNotFound, apierror.NotFound)
		requireError(t, call(t, api, staff, http.MethodGet, at("-200", "43"), nil), http.StatusBadRequest, apierror.BadRequest)
	})

	t.Run("tiles are public, and need a basemap", func(t *testing.T) {
		requireError(t, call(t, api, person{}, http.MethodGet, "/v1/map-tiles/0/0/0", nil), http.StatusServiceUnavailable, apierror.ProviderNotConfigured)
	})
}
