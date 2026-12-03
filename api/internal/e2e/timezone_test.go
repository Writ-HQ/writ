package e2e

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// clockStep is a moment and the cases overdue then, by number, newest first
// as ListCases gives them.
type clockStep struct {
	now     time.Time
	overdue []int64
}

// "Overdue" is decided on each tenant's own clock, through ListCases'
// needs_attention and Today's counts, outside Eastern time: Saskatchewan,
// which never changes its clocks, and Newfoundland, half an hour off the
// others, on the nights the rest of Canada's clocks change. Each tenant has
// two cases for staff: due 7 March 2026 (the day before daylight time
// begins) and 1 November 2026 (the day it ends).
func TestOverdueOnClocksOutsideEastern(t *testing.T) {
	api := newAPI(t, auth.Options{})
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tests := []struct {
		zone  oapi.TimeZone
		steps []clockStep
	}{
		{
			zone: oapi.AmericaRegina, // UTC-6 all year
			steps: []clockStep{
				// 00:30 on 8 March in Toronto, but still 23:30 on the 7th in Regina.
				{at("2026-03-08T05:30:00Z"), []int64{}},
				{at("2026-03-08T06:30:00Z"), []int64{1}},
				// Ontario is back on standard time; Regina's midnight has not moved.
				{at("2026-11-02T05:30:00Z"), []int64{1}},
				{at("2026-11-02T06:30:00Z"), []int64{2, 1}},
			},
		},
		{
			zone: oapi.AmericaStJohns, // UTC-3:30, UTC-2:30 in daylight time
			steps: []clockStep{
				// Midnight on 8 March is 03:30 UTC (standard time until 2 a.m.).
				{at("2026-03-08T03:15:00Z"), []int64{}},
				{at("2026-03-08T03:45:00Z"), []int64{1}},
				// Back on standard time since 1 November: 23:45 on the 1st,
				// where daylight time would already make it the 2nd.
				{at("2026-11-02T03:15:00Z"), []int64{1}},
				{at("2026-11-02T03:45:00Z"), []int64{2, 1}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(string(tt.zone), func(t *testing.T) {
			api.SetCaseClock(time.Time{})
			tm := newTeam(t, api)
			staff, tenant := tm.people["staff"], tm.tenant.Id
			rec := call(t, api, tm.people["admin"], http.MethodPatch, "/v1/tenants/"+tenant.String(), map[string]any{"time_zone": tt.zone})
			requireStatus(t, rec, http.StatusOK)
			alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
			for _, due := range []string{"2026-03-07", "2026-11-01"} {
				openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Due " + due, "assignee_id": staff.id, "due_on": due})
			}

			for _, step := range tt.steps {
				api.SetCaseClock(step.now)
				when := step.now.Format(time.RFC3339)
				if got := caseNumbers(t, api, staff, tenant, url.Values{"needs_attention": {"true"}}); !slices.Equal(got, step.overdue) {
					t.Errorf("at %s: needs attention = %v, want %v", when, got, step.overdue)
				}
				rec := call(t, api, staff, http.MethodGet, casesPath(tenant), nil)
				requireStatus(t, rec, http.StatusOK)
				for _, c := range decode[oapi.CaseList](t, rec).Data {
					if want := slices.Contains(step.overdue, c.Number); c.NeedsAttention != want {
						t.Errorf("at %s: case %d needs_attention = %v, want %v", when, c.Number, c.NeedsAttention, want)
					}
				}
				if got := taskCounts(getToday(t, api, staff, tenant))[oapi.MyCasesOverdue]; got != int64(len(step.overdue)) {
					t.Errorf("at %s: Today's overdue count = %d, want %d", when, got, len(step.overdue))
				}
			}
		})
	}
	api.SetCaseClock(time.Time{})
}
