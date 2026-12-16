package geo_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/geo"
)

func dataSetIDs(t *testing.T) []uuid.UUID {
	t.Helper()
	sets, err := geo.DataSets(t.Context(), db.Owner)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(sets))
	for i, s := range sets {
		ids[i] = s.ID
	}
	return ids
}

// A postal code that is not one (as some of Statistics Canada's rows
// have) no longer stops the load: the point is kept without it.
func TestAddressesWithBadPostalCodes(t *testing.T) {
	ctx := t.Context()
	const file = `latitude,longitude,street_no,street,city,postal_code,pruid
48.42,-123.36,1,Example Road,Exampleville,V9Z1AA,59
48.43,-123.37,2,Example Road,Exampleville,V9Z 1A2,59
48.44,-123.38,3,Example Road,Exampleville,V9Z 1A,59
`
	src := geo.Source{Name: "Example addresses with bad postal codes", URL: "https://example.test/bad", Licence: "Example licence"}
	r, err := geo.LoadAddresses(ctx, db.Owner, strings.NewReader(file), src, "")
	if err != nil || r.Loaded != 3 || r.Skipped != 0 {
		t.Fatalf("load: %+v, %v; want 3 loaded", r, err)
	}
	var codes []string
	rows, err := db.Owner.Query(ctx, `SELECT coalesce(postal_code, '-') FROM geo_addresses WHERE data_set_id = $1 ORDER BY number_int`, r.DataSetID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		codes = append(codes, c)
	}
	if rows.Err() != nil || !slices.Equal(codes, []string{"-", "V9Z 1A2", "-"}) {
		t.Errorf("postal codes = %v, %v; want only the good one kept", codes, rows.Err())
	}
	if err := geo.RemoveDataSet(ctx, db.Owner, r.DataSetID); err != nil {
		t.Fatal(err)
	}
}

// A load that fails partway leaves no data set behind: the rows already
// committed go with it.
func TestFailedLoadLeavesNothing(t *testing.T) {
	ctx := t.Context()
	before := dataSetIDs(t)
	const areas = `{"type":"Feature","properties":{"CFSAUID":"K9Y"},"geometry":{"type":"Polygon","coordinates":[[[-76,45],[-75,45],[-75,46],[-76,46],[-76,45]]]}}
{"type":"Feature","properties":{"CFSAUID":"K9X"},"geometry":{"type":"Polygon","coordinates":"not coordinates"}}
`
	src := geo.Source{Name: "Example areas that fail", URL: "https://example.test/fail", Licence: "Example licence"}
	r, err := geo.LoadPostalAreas(ctx, db.Owner, strings.NewReader(areas), src, "CFSAUID")
	if err == nil || r.Loaded != 1 {
		t.Fatalf("load: %+v, %v; want a failure after one area", r, err)
	}
	if after := dataSetIDs(t); slices.Contains(after, r.DataSetID) || len(after) != len(before) {
		t.Errorf("data sets after the failure: %v; want as before, %v", after, before)
	}
	var areasLeft int
	if err := db.Owner.QueryRow(ctx, `SELECT count(*) FROM geo_postal_areas WHERE data_set_id = $1`, r.DataSetID).Scan(&areasLeft); err != nil || areasLeft != 0 {
		t.Errorf("areas left: %d, %v; want none", areasLeft, err)
	}
}

func TestListAndRemoveDataSets(t *testing.T) {
	ctx := t.Context()
	src := geo.Source{Name: "Example addresses to remove", URL: "https://example.test/remove", Licence: "Example licence"}
	r, err := geo.LoadAddresses(ctx, db.Owner, strings.NewReader(addressesCSV), src, "")
	if err != nil {
		t.Fatal(err)
	}
	sets, err := geo.DataSets(ctx, db.Owner)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(sets, func(s geo.DataSet) bool { return s.ID == r.DataSetID })
	if i < 0 || sets[i].Kind != "addresses" || sets[i].Rows != 3 || sets[i].Name != src.Name {
		t.Fatalf("listed: %+v; want the new set with 3 rows", sets)
	}
	if err := geo.RemoveDataSet(ctx, db.Owner, r.DataSetID); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(dataSetIDs(t), r.DataSetID) {
		t.Error("the set is still listed")
	}
	if err := geo.RemoveDataSet(ctx, db.Owner, r.DataSetID); !errors.Is(err, geo.ErrNoDataSet) {
		t.Errorf("removing again: %v; want ErrNoDataSet", err)
	}
	// The API's role reads reference data and changes none of it.
	if _, err := db.App.Exec(ctx, `DELETE FROM geo_data_sets`); err == nil {
		var n int
		if err := db.Owner.QueryRow(ctx, `SELECT count(*) FROM geo_data_sets`).Scan(&n); err != nil || n == 0 {
			t.Errorf("writ_app deleted data sets: %d left, %v", n, err)
		}
	}
}
