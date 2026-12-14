package geo_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/database/dbtest"
	"github.com/Writ-HQ/writ/api/internal/geo"
	"github.com/Writ-HQ/writ/api/internal/geo/geodb"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

var db *dbtest.DB

func TestMain(m *testing.M) { os.Exit(dbtest.Run(m, &db)) }

// The reference data is made up: a town, Exampleton, in a square around
// (-75.5, 45.5) that is one postal area (K9Z) and two ridings split at
// longitude -75.55.
// The third row has no city, only the census subdivision's name, as whole
// providers in the Open Database of Addresses do.
const addressesCSV = `latitude,longitude,street_no,street,city,postal_code,pruid,csdname
45.50,-75.50,100,Example Street,Exampleton,K9Z 1A1,35,Exampleton
45.51,-75.51,120,Example Street,Exampleton,K9Z 1A2,35,Exampleton
45.60,-75.60,8,rue Principale,,K9Z1A3,35,Exampleton
,,9,Nowhere Street,Exampleton,,35,Exampleton
`

const postalAreas = `{"type":"Feature","properties":{"CFSAUID":"K9Z"},"geometry":{"type":"Polygon","coordinates":[[[-76,45],[-75,45],[-75,46],[-76,46],[-76,45]]]}}
{"type":"Feature","properties":{"CFSAUID":"nope"},"geometry":{"type":"Polygon","coordinates":[[[-76,45],[-75,45],[-75,46],[-76,46],[-76,45]]]}}
`

const ridings = `{"type":"FeatureCollection","features":[
{"type":"Feature","properties":{"FED_NUM":99001,"ED_NAMEE":"Example West","ED_NAMEF":"Lakeview-Ouest"},"geometry":{"type":"Polygon","coordinates":[[[-76,45],[-75.55,45],[-75.55,46],[-76,46],[-76,45]]]}},
{"type":"Feature","properties":{"FED_NUM":99002,"ED_NAMEE":"Example East","ED_NAMEF":"Lakeview-Est"},"geometry":{"type":"Polygon","coordinates":[[[-75.55,45],[-75,45],[-75,46],[-75.55,46],[-75.55,45]]]}}
]}`

func loadReference(t *testing.T, effective time.Time) uuid.UUID {
	t.Helper()
	ctx := t.Context()
	src := geo.Source{Name: "Example addresses", URL: "https://example.test/data", Licence: "Example licence"}
	if effective.IsZero() {
		r, err := geo.LoadAddresses(ctx, db.Owner, strings.NewReader(addressesCSV), src, "")
		if err != nil || r.Loaded != 3 || r.Skipped != 1 {
			t.Fatalf("loading addresses: %+v, %v; want 3 loaded and 1 skipped", r, err)
		}
		r, err = geo.LoadPostalAreas(ctx, db.Owner, strings.NewReader(postalAreas), src, "CFSAUID")
		if err != nil || r.Loaded != 1 || r.Skipped != 1 {
			t.Fatalf("loading postal areas: %+v, %v; want 1 loaded and 1 skipped", r, err)
		}
		effective = time.Date(2025, 4, 28, 0, 0, 0, 0, time.UTC)
	}
	r, err := geo.LoadDistricts(ctx, db.Owner, strings.NewReader(ridings), geo.DistrictSet{
		Level: "federal", NameEN: "Example boundaries", NameFR: "Limites exemples", EffectiveOn: effective, Source: src,
		CodeProperty: "FED_NUM", NameENProperty: "ED_NAMEE", NameFRProperty: "ED_NAMEF",
	})
	if err != nil || r.Loaded != 2 {
		t.Fatalf("loading ridings: %+v, %v; want 2 loaded", r, err)
	}
	return r.DataSetID
}

func ptr(s string) *string { return &s }

func TestPlacingHouseholds(t *testing.T) {
	ctx := t.Context()
	setID := loadReference(t, time.Time{})

	tenantID, userID := uuid.Must(uuid.NewV7()), uuid.New()
	type home struct {
		line1, city, postal, country string
		want                         geo.Accuracy
		riding                       string
	}
	homes := []home{
		{"100 Example St", "Exampleton", "K9Z 1A1", "CA", geo.AccuracyAddress, "Example East"},
		{"Apt 3, 110 Example Street", "Exampleton", "K9Z 1A1", "CA", geo.AccuracyStreet, "Example East"},
		{"5 Unknown Road", "Exampleton", "K9Z 9Z9", "CA", geo.AccuracyPostalArea, "Example East"},
		{"100 Example Street", "Some Other Name", "K9Z 1A1", "CA", geo.AccuracyAddress, "Example East"},
		{"8 Rue Principale", "EXAMPLETON", "", "CA", geo.AccuracyAddress, "Example West"},
		{"1 Example Avenue", "Example City", "12345", "US", geo.AccuracyNone, ""},
	}
	ids := make([]uuid.UUID, len(homes))
	people := make([]uuid.UUID, len(homes))
	err := database.WithTenant(ctx, db.App, tenantID, userID, func(tx pgx.Tx) error {
		if _, err := tenantsdb.New(tx).CreateTenant(ctx, tenantsdb.CreateTenantParams{
			ID: tenantID, Name: "Example Office", Slug: "example-" + tenantID.String()[:8], Kind: "office", DefaultLocale: "en",
			BillingStatus: "comped", TimeZone: "America/Toronto",
		}); err != nil {
			return err
		}
		q := contactsdb.New(tx)
		for i, h := range homes {
			region := ptr("ON")
			if h.country != "CA" {
				region = ptr("NY")
			}
			var postal *string
			if h.postal != "" {
				postal = ptr(h.postal)
			}
			row, err := q.CreateHousehold(ctx, contactsdb.CreateHouseholdParams{
				Line1: h.line1, City: h.city, Region: region, PostalCode: postal, Country: h.country, AddressKey: uuid.NewString(),
			})
			if err != nil {
				return err
			}
			ids[i] = row.ID
			p, err := q.CreatePerson(ctx, contactsdb.CreatePersonParams{HouseholdID: uuid.NullUUID{UUID: row.ID, Valid: true}, FirstName: "Example", LastName: "Person"})
			if err != nil {
				return err
			}
			people[i] = p.ID
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	n, err := geo.Place(ctx, db.App, geo.PostGIS{}, tenantID)
	if err != nil || n != len(homes) {
		t.Fatalf("first scan placed %d (%v), want %d", n, err, len(homes))
	}
	err = database.WithSystem(ctx, db.App, tenantID, func(tx pgx.Tx) error {
		q := geodb.New(tx)
		for i, h := range homes {
			p, err := q.GetHouseholdPoint(ctx, ids[i])
			if err != nil {
				return err
			}
			if geo.Accuracy(p.Accuracy) != h.want {
				t.Errorf("%q, %q: placed by %s, want %s", h.line1, h.city, p.Accuracy, h.want)
			}
			ds, err := q.HouseholdDistricts(ctx, ids[i])
			if err != nil {
				return err
			}
			got := ""
			if len(ds) == 1 {
				got = ds[0].NameEn
			}
			if len(ds) > 1 || got != h.riding {
				t.Errorf("%q: ridings %v, want %q", h.line1, ds, h.riding)
			}
		}
		// The riding is a list filter: contacts asks households_in_district.
		var east uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM electoral_districts WHERE set_id = $1 AND code = '99002'", setID).Scan(&east); err != nil {
			return err
		}
		rows, err := contactsdb.New(tx).ListPeople(ctx, contactsdb.ListPeopleParams{DistrictID: uuid.NullUUID{UUID: east, Valid: true}, PageSize: 50})
		if err != nil {
			return err
		}
		if len(rows) != 4 {
			t.Errorf("people in Example East = %d, want 4", len(rows))
		}
		names, err := geo.RidingNames(ctx, tx, ids)
		if err != nil {
			return err
		}
		if names[ids[4]] != [2]string{"Example West", "Lakeview-Ouest"} || len(names) != 5 {
			t.Errorf("riding names for the export = %v", names)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Nothing changed: nothing is placed again.
	if n, err := geo.Place(ctx, db.App, geo.PostGIS{}, tenantID); err != nil || n != 0 {
		t.Errorf("second scan placed %d (%v), want 0", n, err)
	}

	// A changed address is placed again; the others are not.
	err = database.WithTenant(ctx, db.App, tenantID, userID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE households SET line1 = '120 Example Street' WHERE id = $1", ids[1])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := geo.Place(ctx, db.App, geo.PostGIS{}, tenantID); err != nil || n != 1 {
		t.Errorf("scan after a change placed %d (%v), want 1", n, err)
	}

	// New reference data places everyone again.
	loadReference(t, time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC))
	if n, err := geo.Place(ctx, db.App, geo.PostGIS{}, tenantID); err != nil || n != len(homes) {
		t.Errorf("scan after new boundaries placed %d (%v), want %d", n, err, len(homes))
	}
	err = database.WithSystem(ctx, db.App, tenantID, func(tx pgx.Tx) error {
		ds, err := geodb.New(tx).HouseholdDistricts(ctx, ids[0])
		if err != nil || len(ds) != 2 {
			t.Errorf("after a second set, a household is in %d ridings (%v), want 2", len(ds), err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Before an operator loads any reference data the database says -infinity
// for when it changed, which Go cannot read; the scan must still start.
// The reference tables are emptied in a transaction that is rolled back,
// so the other tests' data stays.
func TestDataChangedAtWithoutReferenceData(t *testing.T) {
	ctx := t.Context()
	tx, err := db.Superuser.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "TRUNCATE geo_data_sets, district_sets CASCADE"); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := tx.QueryRow(ctx, "SELECT geo_data_changed_at()::text").Scan(&raw); err != nil || raw != "-infinity" {
		t.Fatalf("geo_data_changed_at() = %q (%v), want -infinity with no reference data", raw, err)
	}
	got, err := geodb.New(tx).DataChangedAt(ctx)
	if err != nil || !got.Equal(time.Unix(0, 0)) {
		t.Fatalf("DataChangedAt = %v (%v), want the epoch", got, err)
	}
}
