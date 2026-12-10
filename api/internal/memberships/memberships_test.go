package memberships

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/memberships/membershipsdb"
)

func d(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestTermEnd(t *testing.T) {
	for _, c := range []struct {
		start  string
		months int
		want   string
	}{
		{"2030-06-15", 12, "2031-06-14"},
		{"2030-06-15", 1, "2030-07-14"},
		{"2030-01-01", 1, "2030-01-31"},
		{"2030-01-31", 1, "2030-02-27"},
		{"2032-01-31", 1, "2032-02-28"},
		{"2030-12-15", 3, "2031-03-14"},
		{"2032-02-29", 12, "2033-02-27"},
		{"2030-08-31", 6, "2031-02-27"},
		{"2030-03-01", 24, "2032-02-29"},
	} {
		if got := TermEnd(d(c.start), &c.months); got.Format(time.DateOnly) != c.want {
			t.Errorf("%s + %d months ends %s, want %s", c.start, c.months, got.Format(time.DateOnly), c.want)
		}
	}
	if TermEnd(d("2030-06-15"), nil) != nil {
		t.Error("a term for life has an end")
	}
}

func TestStatusOn(t *testing.T) {
	today := d("2030-06-15")
	day := func(s string) *time.Time { v := d(s); return &v }
	for name, c := range map[string]struct {
		joined, ends, cancelled *time.Time
		monthly                 bool
		want                    Status
	}{
		"pending":              {nil, nil, nil, false, Pending},
		"for life":             {day("2020-01-01"), nil, nil, false, Active},
		"active":               {day("2030-01-01"), day("2030-07-16"), nil, false, Active},
		"ending in 30 days":    {day("2030-01-01"), day("2030-07-15"), nil, false, Ending},
		"ending today":         {day("2029-06-15"), day("2030-06-15"), nil, false, Ending},
		"monthly, ending soon": {day("2030-06-01"), day("2030-06-30"), nil, true, Active},
		"monthly, last day":    {day("2030-05-16"), day("2030-06-15"), nil, true, Active},
		"monthly, lapsed":      {day("2030-05-15"), day("2030-06-14"), nil, true, Lapsed},
		"lapsed yesterday":     {day("2029-06-14"), day("2030-06-14"), nil, false, Lapsed},
		"cancelled":            {day("2030-01-01"), day("2031-01-01"), day("2030-02-01"), false, Cancelled},
	} {
		if got := StatusOn(c.joined, c.ends, c.cancelled, c.monthly, today); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestMergedDays(t *testing.T) {
	day := func(s string) *time.Time { v := d(s); return &v }
	by := uuid.NullUUID{UUID: uuid.New(), Valid: true}
	k := membershipsdb.PersonMembership{ID: uuid.New(), JoinedOn: day("2030-01-01"), EndsOn: day("2030-12-31")}
	m := membershipsdb.PersonMembership{JoinedOn: day("2029-03-01"), EndsOn: day("2030-02-28"), CancelledAt: day("2030-01-01"), CancelledBy: by}
	got := mergedDays(k, m)
	if got.ID != k.ID || *got.JoinedOn != d("2029-03-01") || *got.EndsOn != d("2030-12-31") || got.CancelledAt != nil {
		t.Errorf("combined = %+v", got)
	}
	// For life wins; cancelled only when both are.
	k.EndsOn, k.CancelledAt, k.CancelledBy = nil, day("2029-01-01"), by
	if got := mergedDays(k, m); got.EndsOn != nil || got.CancelledAt == nil || *got.CancelledAt != d("2030-01-01") {
		t.Errorf("for life and both cancelled = %+v", got)
	}
	// A pending one takes the other's days.
	p := membershipsdb.PersonMembership{ID: uuid.New()}
	if got := mergedDays(p, m); *got.JoinedOn != d("2029-03-01") || *got.EndsOn != d("2030-02-28") {
		t.Errorf("pending kept = %+v", got)
	}
	if got := mergedDays(m, p); *got.EndsOn != d("2030-02-28") {
		t.Errorf("pending merged in = %+v", got)
	}
}

func TestOccasion(t *testing.T) {
	id := uuid.MustParse("6f1c2b4e-0000-4000-8000-000000000001")
	if got := occasion(id, d("2030-07-15"), 30); got != "membership:"+id.String()+":2030-07-15:30" {
		t.Errorf("occasion = %s", got)
	}
}

func TestTypeName(t *testing.T) {
	gold, or := "Gold", "Or"
	if typeName(&gold, &or, "en") != "Gold" || typeName(&gold, &or, "fr") != "Or" {
		t.Error("a type's own names are not used")
	}
	// A type with one name has it in both languages.
	if typeName(&gold, nil, "fr") != "Gold" || typeName(nil, &or, "en") != "Or" {
		t.Error("the other language's name does not stand in")
	}
	if describe(membershipsdb.MembershipType{NameEn: &gold}, "fr") != "Adhésion : Gold" {
		t.Error("describe does not fall back")
	}
}

func TestEveryTimelineKindHasAnItemKind(t *testing.T) {
	for _, k := range []TimelineKind{Started, Renewed, CancelledNow} {
		if got := (TimelineEntry{Kind: k}).ItemKind(); got == "" || !got.Valid() {
			t.Errorf("%s: item kind %q", k, got)
		}
	}
}
