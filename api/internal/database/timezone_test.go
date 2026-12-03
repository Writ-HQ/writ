package database_test

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/db/migrations"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// The database's list of time zones (tenants_time_zone_check) is
// tenants.TimeZones. The contract's is checked in the tenants package and
// the web app's in web/src/lib/workspace/time-zone.test.ts.
func TestTimeZonesMatchTheDatabase(t *testing.T) {
	var def string
	err := db.Superuser.QueryRow(t.Context(), `
		SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'tenants'::regclass AND conname = 'tenants_time_zone_check'`).Scan(&def)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(def, -1) {
		got = append(got, m[1])
	}
	want := slices.Clone(tenants.TimeZones)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("tenants_time_zone_check allows %v, want tenants.TimeZones = %v", got, want)
	}
}

// migrationSections returns the Up and Down halves of a goose migration.
func migrationSections(t *testing.T, name string) (up, down string) {
	t.Helper()
	raw, err := fs.ReadFile(migrations.FS, name)
	if err != nil {
		t.Fatal(err)
	}
	up, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatalf("%s has no Down section", name)
	}
	return strings.TrimPrefix(up, "-- +goose Up"), down
}

// Migration 00032 can be rolled back with a tenant already on one of the
// zones it adds: the tenant moves to the zone with the same standard time,
// and the narrower check returns. Run in a transaction that is rolled back.
func TestTimeZoneMigrationRollsBack(t *testing.T) {
	ctx := t.Context()
	creston := seedTenant(t)
	toronto := seedTenant(t)
	if _, err := db.Superuser.Exec(ctx, "UPDATE tenants SET time_zone = 'America/Creston' WHERE id = $1", creston.tenant.ID); err != nil {
		t.Fatal(err)
	}
	_, down := migrationSections(t, "00032_tenant_time_zone_standard_all_year.sql")

	tx, err := db.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, down); err != nil {
		t.Fatalf("Down: %v", err)
	}
	zoneOf := func(id string) string {
		t.Helper()
		var zone string
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", id); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, "SELECT time_zone FROM tenants WHERE id = $1::uuid", id).Scan(&zone); err != nil {
			t.Fatal(err)
		}
		return zone
	}
	if got := zoneOf(creston.tenant.ID.String()); got != "America/Edmonton" {
		t.Errorf("after Down, a Creston tenant is on %q, want America/Edmonton", got)
	}
	if got := zoneOf(toronto.tenant.ID.String()); got != "America/Toronto" {
		t.Errorf("after Down, a Toronto tenant is on %q", got)
	}
	var forced bool
	if err := tx.QueryRow(ctx, "SELECT relforcerowsecurity FROM pg_class WHERE oid = 'tenants'::regclass").Scan(&forced); err != nil {
		t.Fatal(err)
	}
	if !forced {
		t.Error("Down left row-level security on tenants unforced")
	}
	// app.tenant_id is the Toronto tenant's now (zoneOf), so the update
	// reaches it.
	if _, err := tx.Exec(ctx, "UPDATE tenants SET time_zone = 'America/Creston' WHERE id = $1", toronto.tenant.ID); err == nil {
		t.Error("after Down, the check still allows America/Creston")
	}
}

// And forward again: Up after Down allows the three zones once more.
func TestTimeZoneMigrationReapplies(t *testing.T) {
	ctx := t.Context()
	d := seedTenant(t)
	up, down := migrationSections(t, "00032_tenant_time_zone_standard_all_year.sql")
	tx, err := db.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, section := range []string{down, up} {
		if _, err := tx.Exec(ctx, section); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", d.tenant.ID.String()); err != nil {
		t.Fatal(err)
	}
	tag, err := tx.Exec(ctx, "UPDATE tenants SET time_zone = 'America/Blanc-Sablon' WHERE id = $1", d.tenant.ID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Errorf("after Down and Up, choosing America/Blanc-Sablon = %v, %v rows", err, tag.RowsAffected())
	}
}
