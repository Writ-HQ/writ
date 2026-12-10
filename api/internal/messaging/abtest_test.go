package messaging

import (
	"errors"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

func TestValidTest(t *testing.T) {
	en := &Content{Subject: "Town hall", Body: "Join us."}
	fr := &Content{Subject: "Assemblée publique", Body: "Joignez-vous à nous."}
	s := func(v string) *string { return &v }
	tests := []struct {
		name   string
		test   *SubjectTest
		en, fr *Content
		field  string
	}{
		{"none", nil, en, fr, ""},
		{"both languages", &SubjectTest{SubjectEN: s("Come"), SubjectFR: s("Venez"), Share: 10, WaitHours: 4}, en, fr, ""},
		{"English only", &SubjectTest{SubjectEN: s("Come"), Share: 25, WaitHours: 24}, en, nil, ""},
		{"no text yet", &SubjectTest{SubjectEN: s("Come"), Share: 10, WaitHours: 4}, nil, nil, "ab_test"},
		{"French missing", &SubjectTest{SubjectEN: s("Come"), Share: 10, WaitHours: 4}, en, fr, "ab_test.subject_fr"},
		{"French not written", &SubjectTest{SubjectEN: s("Come"), SubjectFR: s("Venez"), Share: 10, WaitHours: 4}, en, nil, "ab_test.subject_fr"},
		{"same as A", &SubjectTest{SubjectEN: s(" Town hall "), Share: 10, WaitHours: 4}, en, nil, "ab_test.subject_en"},
		{"blank", &SubjectTest{SubjectEN: s("  "), Share: 10, WaitHours: 4}, en, nil, "ab_test.subject_en"},
		{"two lines", &SubjectTest{SubjectEN: s("Come\nnow"), Share: 10, WaitHours: 4}, en, nil, "ab_test.subject_en"},
		{"share", &SubjectTest{SubjectEN: s("Come"), Share: 30, WaitHours: 4}, en, nil, "ab_test.share"},
		{"no wait", &SubjectTest{SubjectEN: s("Come"), Share: 10, WaitHours: 0}, en, nil, "ab_test.wait_hours"},
		{"too long a wait", &SubjectTest{SubjectEN: s("Come"), Share: 10, WaitHours: 25}, en, nil, "ab_test.wait_hours"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validTest(tt.test, tt.en, tt.fr)
			var invalidErr *InvalidError
			switch {
			case tt.field == "" && err != nil:
				t.Errorf("err = %v", err)
			case tt.field != "" && (!errors.As(err, &invalidErr) || invalidErr.Field != tt.field):
				t.Errorf("err = %v, want one about %s", err, tt.field)
			}
		})
	}
	trimmed := &SubjectTest{SubjectEN: s("  Come  "), Share: 10, WaitHours: 4}
	if err := validTest(trimmed, en, nil); err != nil || *trimmed.SubjectEN != "Come" {
		t.Errorf("trimmed = %q, %v", *trimmed.SubjectEN, err)
	}
}

func TestByClicks(t *testing.T) {
	row := func(variant string, sent, clicked int32) messagingdb.VariantStatsRow {
		return messagingdb.VariantStatsRow{Variant: variant, Sent: sent, Clicked: clicked}
	}
	tests := []struct {
		name  string
		stats []messagingdb.VariantStatsRow
		want  string
	}{
		{"B by rate", []messagingdb.VariantStatsRow{row("a", 100, 5), row("b", 100, 12)}, VariantB},
		{"A by rate", []messagingdb.VariantStatsRow{row("a", 100, 12), row("b", 100, 5)}, VariantA},
		// More clicks, but from more people sent it: a lower rate.
		{"rate, not count", []messagingdb.VariantStatsRow{row("a", 50, 10), row("b", 100, 15)}, VariantA},
		{"tie", []messagingdb.VariantStatsRow{row("a", 100, 7), row("b", 100, 7)}, VariantA},
		{"no clicks", []messagingdb.VariantStatsRow{row("a", 100, 0), row("b", 100, 0)}, VariantA},
		{"nothing counted", nil, VariantA},
	}
	for _, tt := range tests {
		if got := byClicks(tt.stats); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestVersionsFor(t *testing.T) {
	b := "Venez"
	m := Mailing{
		EN:   &Content{Subject: "Town hall", Body: "Join us."},
		FR:   &Content{Subject: "Assemblée publique", Body: "Joignez-vous à nous."},
		Test: &SubjectTest{SubjectFR: &b},
	}
	if got := versionsFor(m, VariantA); got["en"].Subject != "Town hall" || got["fr"].Subject != "Assemblée publique" {
		t.Errorf("A = %+v", got)
	}
	got := versionsFor(m, VariantB)
	if got["fr"].Subject != "Venez" || got["fr"].Body != "Joignez-vous à nous." || got["en"].Subject != "Town hall" {
		t.Errorf("B = %+v", got)
	}
	if m.FR.Subject != "Assemblée publique" {
		t.Error("versionsFor changed the mailing")
	}
	if testGroupSize(1000, 10) != 100 || testGroupSize(1999, 25) != 499 {
		t.Error("group sizes are not rounded down")
	}
}

// The mail settings say whether clicks are counted, set or not, so the
// web app can say how a test's winner is chosen (decision 0061).
func TestSettingsReportClicks(t *testing.T) {
	for _, clicks := range []bool{false, true} {
		svc := NewService(nil, nil, true).WithClicks(clicks)
		if got := toAPISettings(nil, svc.ClicksCounted()); got.ClicksCounted != clicks || got.Configured {
			t.Errorf("unset, clicks %v: %+v", clicks, got)
		}
		if got := toAPISettings(&Settings{FromName: "Example Office"}, svc.ClicksCounted()); got.ClicksCounted != clicks || !got.Configured {
			t.Errorf("set, clicks %v: %+v", clicks, got)
		}
	}
}
