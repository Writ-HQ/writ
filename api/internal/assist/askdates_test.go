package assist

import (
	"testing"
	"time"
)

func TestWithoutDates(t *testing.T) {
	for _, tt := range []struct{ asked, text, want string }{
		{"Tell them we are closed on Monday", "Closed Monday, December 28, 2026.", "Closed Monday, ."},
		{"Tell them we are closed on Monday", "Closed December 29.", "Closed December 29."},
		{"Tell them we are closed on Monday", "Closed December 28, 2027.", "Closed December 28, 2027."},
		{"Dis-leur que le bureau est fermé lundi", "Fermé le lundi 28 décembre 2026.", "Fermé le lundi ."},
		{"Closed on January 1", "Closed January 1st, 2027.", "Closed ."},
		{"Closed on January 1", "Closed January 1, 2026.", "Closed January 1, 2026."},
		{"Fermé le 1 janvier", "Fermé le 1er janvier 2027.", "Fermé le ."},
		{"Closed tomorrow", "Closed on December 25.", "Closed on ."},
		{"Closed on February 30", "Closed February 30.", "Closed February 30."},
	} {
		r := newAskRun()
		r.today, r.asked = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), tt.asked
		r.sawNumbers(tt.asked)
		if got := r.withoutDates(tt.text); got != tt.want {
			t.Errorf("%s / %s: %q, want %q", tt.asked, tt.text, got, tt.want)
		}
	}
}

// Late in December, "January 4" is next year's.
func TestComingYear(t *testing.T) {
	r := newAskRun()
	r.today, r.asked = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), "Closed on January 1, open on January 4. We got the form on October 14."
	r.sawNumbers(r.asked)
	for in, want := range map[string]string{
		"Closed January 1, 2026, open January 4, 2026.": "Closed January 1, 2027, open January 4, 2027.",
		"Fermé le 1er janvier 2026.":                    "Fermé le 1er janvier 2027.",
		"We got it on October 14, 2026.":                "We got it on October 14, 2026.",
		"Closed January 1.":                             "Closed January 1.",
		"Born January 9, 2026.":                         "Born January 9, 2026.",
	} {
		if got := r.comingYear(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	if got := r.coming(day(2026, 1, 4)); got != day(2027, 1, 4) {
		t.Errorf("due %v", got)
	}
	if got := r.coming(day(2026, 12, 1)); got != day(2026, 12, 1) {
		t.Errorf("a day just gone became %v", got)
	}
	r.asked = "Closed on January 1, 2026"
	if got := r.coming(day(2026, 1, 1)); got != day(2026, 1, 1) {
		t.Errorf("a year they gave became %v", got)
	}
}
