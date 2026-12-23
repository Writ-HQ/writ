package assist

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Due on Monday at 7 a.m. on the workspace's own clock, and only then.
func TestBriefingDue(t *testing.T) {
	tenant := uuid.New()
	tests := []struct {
		name, zone string
		at         time.Time
		due        bool
		week       string
	}{
		{"Monday 7:30 in Toronto", "America/Toronto", time.Date(2026, 12, 21, 12, 30, 0, 0, time.UTC), true, "2026-12-21"},
		{"Monday 6:59 in Toronto", "America/Toronto", time.Date(2026, 12, 21, 11, 59, 0, 0, time.UTC), false, ""},
		{"Monday 8:00 in Toronto", "America/Toronto", time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC), false, ""},
		{"Monday 7:00 in Vancouver (UTC-7 all year from 2026)", "America/Vancouver", time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC), true, "2026-12-21"},
		{"Monday 7:00 UTC, Sunday in St. John's", "America/St_Johns", time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC), false, ""},
		{"Tuesday 7:00", "America/Toronto", time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args, due := BriefingDue(tenant, tt.zone, tt.at)
			if due != tt.due || args.WeekOf != tt.week || (due && args.TenantID != tenant) {
				t.Errorf("BriefingDue = %+v, %v; want %v, %q", args, due, tt.due, tt.week)
			}
		})
	}
	loc, _ := time.LoadLocation("America/Halifax")
	if got := weekOf(time.Date(2026, 12, 27, 23, 0, 0, 0, loc), loc).Format(time.DateOnly); got != "2026-12-21" {
		t.Errorf("weekOf(a Sunday) = %s", got)
	}
}

func TestParseBriefing(t *testing.T) {
	var body BriefingBody
	text := `Here it is: {"headline": " A busy week. ", "themes": [{"theme": "Small", "cases": 2}, {"theme": "Big", "cases": 40},
		{"theme": "", "cases": 3}, {"theme": "Only one", "cases": 1}, {"theme": "c", "cases": 2}, {"theme": "d", "cases": 2}, {"theme": "e", "cases": 2}, {"theme": "f", "cases": 2}],
		"solved": ["One.", " ", "Two.", "3", "4", "5", "6"]}`
	if !parseBriefing(text, &body, 10) {
		t.Fatal("not read")
	}
	if body.Headline != "A busy week." || len(body.Themes) != maxThemes || body.Themes[0].Theme != "Big" || body.Themes[0].Cases != 10 ||
		len(body.Solved) != maxSolved || body.Solved[1] != "Two." {
		t.Errorf("body = %+v", body)
	}
	// A theme needs two cases, whatever the model says.
	var small BriefingBody
	if !parseBriefing(`{"headline": "h", "themes": [{"theme": "Only one", "cases": 1}]}`, &small, 10) || len(small.Themes) != 0 {
		t.Errorf("themes = %+v", small.Themes)
	}
	if parseBriefing("No JSON here.", &BriefingBody{}, 1) {
		t.Error("read an answer with no JSON")
	}
}

func TestBriefingText(t *testing.T) {
	b := BriefingBody{
		Language: "fr", WeekOf: "2026-12-21",
		Counts: BriefingCounts{Opened: 3, OpenedLast: 1, Closed: 1, Open: 2, Waiting: 1},
		Topics: []BriefingTopic{{Topic: "Passeports", Cases: 2}, {Cases: 1}},
		Themes: []BriefingTheme{{Theme: "Retards de passeports", Cases: 2}},
	}
	subject, paragraphs := BriefingText(b)
	all := strings.Join(paragraphs, "\n")
	if !strings.Contains(subject, "semaine du 2026-12-21") || !strings.Contains(all, "3 ouverts") ||
		!strings.Contains(all, "Passeports (2), sans sujet (1)") || !strings.Contains(all, "• Retards de passeports (2)") ||
		!strings.Contains(all, "rédigés par l’IA") || strings.Contains(all, "Réglés") {
		t.Errorf("%s\n%s", subject, all)
	}
	// Writ's own counts only: nothing says AI.
	_, paragraphs = BriefingText(BriefingBody{Language: "en"})
	if all := strings.Join(paragraphs, "\n"); !strings.Contains(all, "No cases were opened") || strings.Contains(all, "AI") {
		t.Errorf("counts only:\n%s", all)
	}
}
