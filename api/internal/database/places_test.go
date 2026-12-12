package database_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/geo/geodb"
)

// placeSeed is a made-up riding: a square around (-75.5, 45.5), in a
// federal set, with a data set of addresses that placed nothing.
type placeSeed struct {
	setID, districtID, dataSetID uuid.UUID
}

// seedPlaces adds, as the superuser, a set of boundaries with one riding
// and a data set, removed again when the test ends.
func seedPlaces(t *testing.T) placeSeed {
	t.Helper()
	ctx := t.Context()
	var s placeSeed
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO district_sets (level, name_en, name_fr, effective_on, source, licence)
		VALUES ('federal', 'Example boundaries', 'Limites exemples', '2025-04-28', 'https://example.test/boundaries', 'Example licence') RETURNING id`).Scan(&s.setID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO electoral_districts (set_id, code, name_en, name_fr, area)
		VALUES ($1, '99001', 'Example Riding', 'Circonscription exemple',
		postgis.ST_Multi(postgis.ST_GeomFromText('POLYGON((-76 45, -75 45, -75 46, -76 46, -76 45))', 4326))) RETURNING id`, s.setID).Scan(&s.districtID); err != nil {
		t.Fatal(err)
	}
	if err := db.Superuser.QueryRow(ctx, `INSERT INTO geo_data_sets (kind, name, source, licence)
		VALUES ('addresses', 'Example addresses', 'https://example.test/addresses', 'Example licence') RETURNING id`).Scan(&s.dataSetID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The test's context has ended by now.
		ctx := context.Background()
		for _, sql := range []string{"DELETE FROM tenant_ridings", "DELETE FROM household_districts", "DELETE FROM household_points",
			"DELETE FROM place_scans", "DELETE FROM electoral_districts", "DELETE FROM district_sets", "DELETE FROM geo_data_sets"} {
			if _, err := db.Superuser.Exec(ctx, sql); err != nil {
				t.Error(err)
			}
		}
	})
	return s
}

func TestTenantCannotReadOrWriteAnotherTenantsPlaces(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	s := seedPlaces(t)
	hash := sha256.Sum256([]byte("an address"))
	place := func(d tenantData) {
		t.Helper()
		err := database.WithTenant(ctx, db.App, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
			q := geodb.New(tx)
			if err := q.SetHouseholdPoint(ctx, geodb.SetHouseholdPointParams{
				HouseholdID: d.household.ID, Lon: pgtype.Float8{Float64: -75.5, Valid: true}, Lat: pgtype.Float8{Float64: 45.5, Valid: true},
				Accuracy: "address", AddressHash: hash[:], DataSetID: uuid.NullUUID{UUID: s.dataSetID, Valid: true},
			}); err != nil {
				return err
			}
			if err := q.SetRiding(ctx, geodb.SetRidingParams{DistrictID: uuid.NullUUID{UUID: s.districtID, Valid: true}, ChosenBy: uuid.NullUUID{UUID: d.user.ID, Valid: true}}); err != nil {
				return err
			}
			return q.SavePlaceScan(ctx, geodb.SavePlaceScanParams{HouseholdsSeenUntil: d.tenant.CreatedAt, DataSeenAt: d.tenant.CreatedAt})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	place(f.a)
	place(f.b)

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := geodb.New(tx)
		if p, err := q.GetHouseholdPoint(ctx, f.a.household.ID); err != nil || p.Accuracy != "address" {
			t.Errorf("tenant A's own point = %v (%v)", p, err)
		}
		if d, err := q.HouseholdDistricts(ctx, f.a.household.ID); err != nil || len(d) != 1 || d[0].ID != s.districtID {
			t.Errorf("tenant A's household's ridings = %v (%v), want the example riding", d, err)
		}
		if _, err := q.GetHouseholdPoint(ctx, f.b.household.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's point: err = %v", err)
		}
		if d, err := q.HouseholdDistricts(ctx, f.b.household.ID); err != nil || len(d) != 0 {
			t.Errorf("tenant A reading tenant B's ridings: %v (%v)", d, err)
		}
		if got, err := q.PointHashes(ctx, []uuid.UUID{f.a.household.ID, f.b.household.ID}); err != nil || len(got) != 1 || got[0].HouseholdID != f.a.household.ID {
			t.Errorf("tenant A's hashes = %v (%v), want its own only", got, err)
		}
		if got, err := q.DistrictsOfHouseholds(ctx, geodb.DistrictsOfHouseholdsParams{SetID: s.setID, Ids: []uuid.UUID{f.a.household.ID, f.b.household.ID}}); err != nil ||
			len(got) != 1 || got[0].HouseholdID != f.a.household.ID {
			t.Errorf("tenant A's ridings of households = %v (%v)", got, err)
		}
		var in []uuid.UUID
		rows, err := tx.Query(ctx, "SELECT households_in_district($1)", s.districtID)
		if err != nil {
			return err
		}
		if in, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil || !slices.Equal(in, []uuid.UUID{f.a.household.ID}) {
			t.Errorf("households_in_district in tenant A = %v (%v), want its own household only", in, err)
		}
		var n int
		for _, table := range []string{"household_points", "household_districts", "tenant_ridings", "place_scans"} {
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != 1 {
				t.Errorf("tenant A sees %d rows of %s (%v), want 1", n, table, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	// Writing into tenant B, or onto its household from tenant A.
	if err := inA(t, `INSERT INTO household_points (tenant_id, household_id, accuracy, address_hash) VALUES ($1, $2, 'none', $3)`,
		f.b.tenant.ID, f.b.household.ID, hash[:]); err == nil {
		t.Error("tenant A added a point in tenant B")
	}
	if err := inA(t, `SELECT geo_set_household_point($1, NULL, NULL, 'none', $2, NULL)`, f.b.household.ID, hash[:]); err == nil {
		t.Error("tenant A placed tenant B's household")
	}
	if err := inA(t, `INSERT INTO household_districts (tenant_id, household_id, set_id, district_id) VALUES ($1, $2, $3, $4)`,
		f.b.tenant.ID, f.b.household.ID, s.setID, s.districtID); err == nil {
		t.Error("tenant A put tenant B's household in a riding")
	}
	if err := inA(t, `INSERT INTO tenant_ridings (tenant_id, district_id) VALUES ($1, $2)`, f.b.tenant.ID, s.districtID); err == nil {
		t.Error("tenant A chose tenant B's riding")
	}
	for _, sql := range []string{"UPDATE household_points SET accuracy = 'none', point = NULL", "UPDATE household_districts SET district_id = NULL",
		"UPDATE tenant_ridings SET district_id = NULL", "UPDATE place_scans SET data_seen_at = now()"} {
		if err := inA(t, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// The API deletes nothing here.
	for _, sql := range []string{"DELETE FROM household_points", "DELETE FROM household_districts", "DELETE FROM tenant_ridings", "DELETE FROM place_scans"} {
		if err := inA(t, sql); err == nil {
			t.Errorf("the API ran %q", sql)
		}
	}
	var points, districts, ridings int
	if err := db.Superuser.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM household_points WHERE tenant_id = $1 AND accuracy = 'address'),
		(SELECT count(*) FROM household_districts WHERE tenant_id = $1 AND district_id IS NOT NULL),
		(SELECT count(*) FROM tenant_ridings WHERE tenant_id = $1 AND district_id IS NOT NULL)`, f.b.tenant.ID).Scan(&points, &districts, &ridings); err != nil {
		t.Fatal(err)
	}
	if points != 1 || districts != 1 || ridings != 1 {
		t.Errorf("tenant B after tenant A's changes: %d points, %d ridings of households, %d riding; want 1 each", points, districts, ridings)
	}
}

func TestReferenceDataIsReadOnlyForTheAPI(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	s := seedPlaces(t)
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		sets, err := geodb.New(tx).ListDistrictSets(ctx)
		if err != nil || len(sets) != 1 || sets[0].Districts != 1 {
			t.Errorf("district sets = %v (%v), want the example set with one riding", sets, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"UPDATE electoral_districts SET name_en = 'Changed'",
		"DELETE FROM district_sets",
		"INSERT INTO geo_data_sets (kind, name, source, licence) VALUES ('addresses', 'x', 'y', 'z')",
		"INSERT INTO geo_addresses (data_set_id, province, municipality, street, number, number_int, point) VALUES ('" + s.dataSetID.String() + "', 'ON', 'x', 'y', '1', 1, postgis.ST_SetSRID(postgis.ST_MakePoint(-75, 45), 4326))",
		"SELECT geo_add_addresses('" + s.dataSetID.String() + "', '{ON}', '{x}', '{y}', '{1}', '{1}', '{NULL}', '{-75}', '{45}')",
		"SELECT geo_add_district('" + s.setID.String() + "', '1', 'x', 'y', '{\"type\":\"Point\",\"coordinates\":[0,0]}')",
	} {
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql)
			return err
		})
		if err == nil {
			t.Errorf("the API ran %q", sql)
		}
	}
}

func TestLiveTenantsListsOnlyIds(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	err := database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT tenant_id FROM live_tenants()")
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if !slices.Contains(ids, f.a.tenant.ID) || !slices.Contains(ids, f.b.tenant.ID) {
			t.Errorf("live_tenants() = %v, want both tenants", ids)
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM tenants").Scan(&n); err != nil || n != 0 {
			t.Errorf("after live_tenants(), tenants shows %d rows (%v), want none", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
