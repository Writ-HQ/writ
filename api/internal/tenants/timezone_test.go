package tenants

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func TestEveryTimeZoneLoads(t *testing.T) {
	for _, zone := range TimeZones {
		if _, err := time.LoadLocation(zone); err != nil {
			t.Errorf("LoadLocation(%q) = %v", zone, err)
		}
		if got := (Tenant{TimeZone: zone}).Location().String(); got != zone {
			t.Errorf("Location for %q = %q", zone, got)
		}
	}
	if got := (Tenant{}).Location().String(); got != DefaultTimeZone {
		t.Errorf("a tenant with no zone uses %q, want %q", got, DefaultTimeZone)
	}
	if !slices.Contains(TimeZones, DefaultTimeZone) {
		t.Errorf("the default %q is not one of TimeZones", DefaultTimeZone)
	}
}

// The places that keep standard time all year have the same offset in
// January and July.
func TestZonesWithoutDaylightTime(t *testing.T) {
	winter := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	summer := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	for zone, want := range map[string]int{
		"America/Atikokan":     -5 * 3600,
		"America/Blanc-Sablon": -4 * 3600,
		"America/Creston":      -7 * 3600,
		"America/Regina":       -6 * 3600,
	} {
		loc := Tenant{TimeZone: zone}.Location()
		_, w := winter.In(loc).Zone()
		_, s := summer.In(loc).Zone()
		if w != want || s != want {
			t.Errorf("%s: offset %d in January and %d in July, want %d all year", zone, w, s, want)
		}
	}
}

// A zone the database would not allow is not used silently: the default
// is, and the log says so, naming the tenant by id only.
func TestUnknownZoneIsLogged(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	id := uuid.New()
	tenant := Tenant{ID: id, Name: "Example Office", TimeZone: "Europe/Paris"}
	if got := tenant.Location().String(); got != DefaultTimeZone {
		t.Errorf("Location for a zone not allowed = %q, want %q", got, DefaultTimeZone)
	}
	logged := buf.String()
	if !strings.Contains(logged, `"level":"ERROR"`) || !strings.Contains(logged, id.String()) || !strings.Contains(logged, "Europe/Paris") {
		t.Errorf("log = %q, want an error naming the tenant id and the zone", logged)
	}
	if strings.Contains(logged, "Example Office") {
		t.Errorf("log carries the tenant's name: %q", logged)
	}

	buf.Reset()
	for _, zone := range TimeZones {
		_ = Tenant{TimeZone: zone}.Location()
	}
	_ = Tenant{}.Location()
	if buf.Len() != 0 {
		t.Errorf("allowed zones logged: %q", buf.String())
	}
}

// contractTimeZones reads the TimeZone enum from the OpenAPI spec the code
// was generated from.
func contractTimeZones(t *testing.T) []string {
	t.Helper()
	var zones []string
	in, inEnum := false, false
	for line := range strings.SplitSeq(string(oapi.Spec), "\n") {
		switch {
		case line == "    TimeZone:":
			in = true
		case !in:
		case strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "     "):
			return zones // the next schema
		case line == "      enum:":
			inEnum = true
		case inEnum && strings.HasPrefix(line, "        - "):
			zones = append(zones, strings.TrimPrefix(line, "        - "))
		case inEnum:
			inEnum = false
		}
	}
	t.Fatal("no TimeZone schema in the spec")
	return nil
}

// The contract's TimeZone enum is TimeZones. The database's CHECK is
// compared in the database tests (TestTimeZonesMatchTheDatabase), and the
// web app's list in web/src/lib/workspace/time-zone.test.ts.
func TestTimeZonesMatchTheContract(t *testing.T) {
	got := contractTimeZones(t)
	if len(got) == 0 {
		t.Fatal("the TimeZone enum is empty")
	}
	want := slices.Clone(TimeZones)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("contract TimeZone enum = %v, want TimeZones = %v", got, want)
	}
	for _, zone := range TimeZones {
		if !oapi.TimeZone(zone).Valid() {
			t.Errorf("generated oapi.TimeZone does not accept %q", zone)
		}
	}
}

func TestToday(t *testing.T) {
	// 03:30 UTC on 2 December: still 1 December in most of Canada, but
	// already 2 December in Newfoundland (UTC-3:30).
	now := time.Date(2026, 12, 2, 3, 30, 0, 0, time.UTC)
	tests := map[string]int{
		"America/St_Johns":  2,
		"America/Halifax":   1,
		"America/Toronto":   1,
		"America/Vancouver": 1,
	}
	for zone, want := range tests {
		got := Tenant{TimeZone: zone}.Today(now)
		if got.Day() != want || got.Location() != time.UTC || got.Hour() != 0 {
			t.Errorf("Today in %s = %v, want 2026-12-%02d at midnight UTC", zone, got, want)
		}
	}
}
