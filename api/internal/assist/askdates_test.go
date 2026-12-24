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
