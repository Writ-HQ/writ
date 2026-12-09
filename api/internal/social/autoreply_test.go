package social

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func toronto(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestTextsMessage(t *testing.T) {
	for _, tc := range []struct {
		texts Texts
		want  string
	}{
		{Texts{EN: "Thanks for writing.", FR: "Merci de votre message."}, "Thanks for writing.\n\nMerci de votre message."},
		{Texts{EN: " Thanks. "}, "Thanks."},
		{Texts{FR: "Merci."}, "Merci."},
		{Texts{EN: "  ", FR: ""}, ""},
	} {
		if got := tc.texts.Message(); got != tc.want {
			t.Errorf("%+v.Message() = %q, want %q", tc.texts, got, tc.want)
		}
	}
}

func TestOfficeOpen(t *testing.T) {
	loc := toronto(t)
	a := DefaultAutoReplies(uuid.New()) // weekdays, 9:00 to 17:00
	for _, tc := range []struct {
		at   time.Time
		want bool
	}{
		{time.Date(2026, 12, 9, 9, 0, 0, 0, loc), true},    // Wednesday, opening
		{time.Date(2026, 12, 9, 16, 59, 0, 0, loc), true},  // just before closing
		{time.Date(2026, 12, 9, 17, 0, 0, 0, loc), false},  // closing
		{time.Date(2026, 12, 9, 8, 59, 0, 0, loc), false},  // before opening
		{time.Date(2026, 12, 12, 11, 0, 0, 0, loc), false}, // Saturday
		{time.Date(2026, 12, 13, 11, 0, 0, 0, loc), false}, // Sunday is day 7
		// 15:00 UTC is 10:00 in Toronto: the tenant's clock decides.
		{time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC), true},
		{time.Date(2026, 12, 9, 23, 0, 0, 0, time.UTC), false},
	} {
		if got := a.Open(tc.at, loc); got != tc.want {
			t.Errorf("Open(%s) = %v, want %v", tc.at.In(loc).Format(time.RFC1123), got, tc.want)
		}
	}
	a.Days = []int{6, 7}
	if !a.Open(time.Date(2026, 12, 13, 11, 0, 0, 0, loc), loc) {
		t.Error("Sunday with days 6 and 7: want open")
	}
}

func TestChooseAutoReply(t *testing.T) {
	loc := toronto(t)
	open := time.Date(2026, 12, 9, 10, 0, 0, 0, loc)
	closed := time.Date(2026, 12, 9, 21, 0, 0, 0, loc)
	both := AutoReplies{
		InstantOn: true, Instant: Texts{EN: "Thanks.", FR: "Merci."},
		AwayOn: true, Away: Texts{EN: "We're closed.", FR: "Nous sommes fermés."},
		Days: []int{1, 2, 3, 4, 5}, Opens: 9 * 60, Closes: 17 * 60,
	}
	recent := func(at time.Time) *time.Time { r := at.Add(-time.Hour); return &r }
	old := func(at time.Time) *time.Time { r := at.Add(-25 * time.Hour); return &r }

	for _, tc := range []struct {
		name     string
		settings AutoReplies
		started  bool
		lastAuto *time.Time
		at, now  time.Time
		want     AutoReplyKind
	}{
		{"first message in hours", both, true, nil, open, open, InstantReply},
		{"later message in hours", both, false, nil, open, open, ""},
		{"first message after hours: away, not both", both, true, nil, closed, closed, AwayReply},
		{"later message after hours", both, false, nil, closed, closed, AwayReply},
		{"already replied today", both, false, recent(closed), closed, closed, ""},
		{"replied over a day ago", both, false, old(closed), closed, closed, AwayReply},
		{"message over an hour old", both, true, nil, closed, closed.Add(2 * time.Hour), ""},
		{"away off", AutoReplies{InstantOn: true, Instant: both.Instant, Days: both.Days, Opens: both.Opens, Closes: both.Closes},
			true, nil, closed, closed, InstantReply},
		{"both off", AutoReplies{Instant: both.Instant, Away: both.Away, Days: both.Days, Opens: both.Opens, Closes: both.Closes},
			true, nil, closed, closed, ""},
		{"on without text", AutoReplies{InstantOn: true, AwayOn: true, Days: both.Days, Opens: both.Opens, Closes: both.Closes},
			true, nil, closed, closed, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, text, ok := ChooseAutoReply(tc.settings, tc.started, tc.lastAuto, tc.at, tc.now, loc)
			if kind != tc.want || ok != (tc.want != "") {
				t.Fatalf("ChooseAutoReply = %q, %v; want %q", kind, ok, tc.want)
			}
			switch kind {
			case InstantReply:
				if text != "Thanks.\n\nMerci." {
					t.Errorf("text = %q", text)
				}
			case AwayReply:
				if text != "We're closed.\n\nNous sommes fermés." {
					t.Errorf("text = %q", text)
				}
			}
		})
	}
}

func TestCheckAutoReplies(t *testing.T) {
	good := DefaultAutoReplies(uuid.New())
	good.InstantOn, good.Instant = true, Texts{FR: "Merci."}
	if err := checkAutoReplies(good); err != nil {
		t.Fatalf("good settings: %v", err)
	}
	for name, change := range map[string]func(*AutoReplies){
		"instant on without text": func(a *AutoReplies) { a.Instant = Texts{} },
		"away on without text":    func(a *AutoReplies) { a.AwayOn = true },
		"too long":                func(a *AutoReplies) { a.Instant.EN = strings.Repeat("a", MaxAutoReplyRunes+1) },
		"not plain text":          func(a *AutoReplies) { a.Away.FR = "a\x00b" },
		"day 0":                   func(a *AutoReplies) { a.Days = []int{0} },
		"day 8":                   func(a *AutoReplies) { a.Days = []int{8} },
		"same day twice":          func(a *AutoReplies) { a.Days = []int{1, 1} },
		"opens after closes":      func(a *AutoReplies) { a.Opens, a.Closes = 18*60, 9*60 },
		"opens at closes":         func(a *AutoReplies) { a.Closes = a.Opens },
	} {
		a := good
		a.Days = []int{1, 2, 3, 4, 5}
		change(&a)
		var invalidErr *InvalidError
		if err := checkAutoReplies(a); !errors.As(err, &invalidErr) {
			t.Errorf("%s: err = %v, want an InvalidError", name, err)
		}
	}
	// No days at all is allowed: the office is never open, so the away
	// message answers every time.
	none := good
	none.Days = nil
	if err := checkAutoReplies(none); err != nil {
		t.Errorf("no days: %v", err)
	}
}

func TestParseClock(t *testing.T) {
	for in, want := range map[string]int{"00:00": 0, "09:30": 570, "23:59": 1439} {
		got, err := parseClock("hours.opens", in)
		if err != nil || got != want {
			t.Errorf("parseClock(%q) = %d, %v; want %d", in, got, err, want)
		}
		if back := formatClock(got); back != in {
			t.Errorf("formatClock(%d) = %q, want %q", got, back, in)
		}
	}
	for _, in := range []string{"", "9:30", "24:00", "12:60", "12:00:00", "noon"} {
		if _, err := parseClock("hours.opens", in); err == nil {
			t.Errorf("parseClock(%q): want an error", in)
		}
	}
}
