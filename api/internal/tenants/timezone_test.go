package tenants

import (
	"testing"
	"time"
)

func TestEveryTimeZoneLoads(t *testing.T) {
	for _, zone := range TimeZones {
		if _, err := time.LoadLocation(zone); err != nil {
			t.Errorf("LoadLocation(%q) = %v", zone, err)
		}
	}
	if got := (Tenant{}).Location().String(); got != DefaultTimeZone {
		t.Errorf("a tenant with no zone uses %q, want %q", got, DefaultTimeZone)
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
