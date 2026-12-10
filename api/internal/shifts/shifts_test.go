package shifts

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func field(err error) string {
	var invalid *InvalidError
	if errors.As(err, &invalid) {
		return invalid.Field
	}
	return ""
}

func TestValidShift(t *testing.T) {
	start := time.Date(2027, 3, 6, 9, 0, 0, 0, time.UTC)
	good := func() ShiftInput {
		return ShiftInput{TitleEN: new("  Food bank  "), StartsAt: start, EndsAt: start.Add(3 * time.Hour), Spots: 4, Place: " Hall "}
	}
	in := good()
	if err := validShift(&in); err != nil {
		t.Fatalf("a good shift: %v", err)
	}
	if *in.TitleEN != "Food bank" || in.TitleFR != nil || in.Place != "Hall" {
		t.Errorf("trimmed to %q, %v, %q", *in.TitleEN, in.TitleFR, in.Place)
	}
	for _, c := range []struct {
		name   string
		change func(*ShiftInput)
		field  string
	}{
		{"no title", func(in *ShiftInput) { in.TitleEN = new("  ") }, "title_en"},
		{"a long title", func(in *ShiftInput) { in.TitleFR = new(strings.Repeat("é", MaxTitleRunes+1)) }, "title_fr"},
		{"a title of two lines", func(in *ShiftInput) { in.TitleEN = new("Food\nbank") }, "title_en"},
		{"a long description", func(in *ShiftInput) { in.DescriptionFR = strings.Repeat("a", MaxDescRunes+1) }, "description_fr"},
		{"a place of two lines", func(in *ShiftInput) { in.Place = "Hall\nRoom 2" }, "place"},
		{"no start", func(in *ShiftInput) { in.StartsAt = time.Time{} }, "starts_at"},
		{"ending as it starts", func(in *ShiftInput) { in.EndsAt = in.StartsAt }, "ends_at"},
		{"longer than a day", func(in *ShiftInput) { in.EndsAt = in.StartsAt.Add(MaxShiftLength + time.Minute) }, "ends_at"},
		{"no spots", func(in *ShiftInput) { in.Spots = 0 }, "spots"},
		{"too many spots", func(in *ShiftInput) { in.Spots = MaxSpots + 1 }, "spots"},
	} {
		in := good()
		c.change(&in)
		if got := field(validShift(&in)); got != c.field {
			t.Errorf("%s: invalid field %q, want %q", c.name, got, c.field)
		}
	}
	// A day exactly is allowed, and a French title alone.
	in = good()
	in.TitleEN, in.TitleFR, in.EndsAt = nil, new("Banque alimentaire"), start.Add(MaxShiftLength)
	if err := validShift(&in); err != nil {
		t.Errorf("a day long, French only: %v", err)
	}
}

func TestValidSlots(t *testing.T) {
	got, err := validSlots([]string{"sat_evening", "mon_morning", "sat_evening"})
	if err != nil || !slices.Equal(got, []string{"mon_morning", "sat_evening"}) {
		t.Errorf("validSlots = %v (%v), want the week's order without repeats", got, err)
	}
	if got, err := validSlots(nil); err != nil || got == nil || len(got) != 0 {
		t.Errorf("validSlots(nil) = %#v (%v), want an empty list", got, err)
	}
	if _, err := validSlots([]string{"mon_night"}); field(err) != "availability" {
		t.Errorf("an unknown slot: %v", err)
	}
	if len(Slots) != 21 {
		t.Errorf("%d slots, want 21", len(Slots))
	}
}

func TestValidHours(t *testing.T) {
	today := time.Date(2027, 3, 6, 0, 0, 0, 0, time.UTC)
	in := HoursInput{WorkedOn: today, Minutes: 90, Note: "  Sorted donations "}
	if err := validHours(&in, today); err != nil || in.Note != "Sorted donations" {
		t.Errorf("good hours: %v, note %q", err, in.Note)
	}
	for _, c := range []struct {
		name  string
		in    HoursInput
		field string
	}{
		{"no day", HoursInput{Minutes: 60}, "worked_on"},
		{"tomorrow", HoursInput{WorkedOn: today.AddDate(0, 0, 1), Minutes: 60}, "worked_on"},
		{"before 2000", HoursInput{WorkedOn: time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC), Minutes: 60}, "worked_on"},
		{"no minutes", HoursInput{WorkedOn: today}, "minutes"},
		{"more than a day", HoursInput{WorkedOn: today, Minutes: MaxMinutes + 1}, "minutes"},
		{"a long note", HoursInput{WorkedOn: today, Minutes: 60, Note: strings.Repeat("a", MaxNoteRunes+1)}, "note"},
	} {
		if got := field(validHours(&c.in, today)); got != c.field {
			t.Errorf("%s: invalid field %q, want %q", c.name, got, c.field)
		}
	}
}

func TestNewPublicKey(t *testing.T) {
	shape := regexp.MustCompile(`^[a-z0-9]{12}$`)
	seen := map[string]bool{}
	for range 100 {
		key, err := newPublicKey()
		if err != nil {
			t.Fatal(err)
		}
		if !shape.MatchString(key) || seen[key] {
			t.Fatalf("key %q: not the database's shape, or seen before", key)
		}
		seen[key] = true
	}
}

func TestTokens(t *testing.T) {
	token, hash, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	if got := tokenHash(token); !slices.Equal(got, hash) || len(hash) != 32 {
		t.Errorf("tokenHash(token) = %x, want %x", got, hash)
	}
	for _, bad := range []string{"", "x", token + "x", token[:len(token)-1], strings.Repeat("A", 43) + "!"} {
		if tokenHash(bad) != nil {
			t.Errorf("tokenHash(%q) is not nil", bad)
		}
	}
}

func TestTitle(t *testing.T) {
	en, fr := new("Food bank"), new("Banque alimentaire")
	for _, c := range []struct {
		en, fr *string
		lang   string
		want   string
	}{
		{en, fr, "en", "Food bank"},
		{en, fr, "fr", "Banque alimentaire"},
		{en, nil, "fr", "Food bank"},
		{nil, fr, "en", "Banque alimentaire"},
		{nil, nil, "en", ""},
	} {
		if got := title(c.en, c.fr, c.lang); got != c.want {
			t.Errorf("title(%v, %v, %s) = %q, want %q", c.en, c.fr, c.lang, got, c.want)
		}
	}
}
