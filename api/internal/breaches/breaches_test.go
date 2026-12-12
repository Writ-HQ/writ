package breaches

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func TestCursor(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	if got, err := decodeCursor(encodeCursor(id)); err != nil || got != id {
		t.Errorf("round trip = %v, %v", got, err)
	}
	if got, err := decodeCursor(""); err != nil || got != uuid.Nil {
		t.Errorf("no cursor = %v, %v", got, err)
	}
	for _, bad := range []string{"!!", "c2hvcnQ", encodeCursor(uuid.Nil)} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestValidLine(t *testing.T) {
	if got, err := validLine("title", "  Lost laptop  ", MaxTitleRunes, true); err != nil || got != "Lost laptop" {
		t.Errorf("trimmed = %q, %v", got, err)
	}
	var inv *InvalidError
	if _, err := validLine("title", " ", MaxTitleRunes, true); !errors.As(err, &inv) || !inv.Required {
		t.Errorf("empty title: %v", err)
	}
	if got, err := validLine("contact_name", "", MaxNameRunes, false); err != nil || got != "" {
		t.Errorf("empty optional line = %q, %v", got, err)
	}
	for _, bad := range []string{"two\nlines", strings.Repeat("é", MaxTitleRunes+1)} {
		if _, err := validLine("title", bad, MaxTitleRunes, true); !errors.As(err, &inv) || inv.Field != "title" {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestValidText(t *testing.T) {
	if _, err := validText("circumstances", "Line one\nLine two\tand a tab", MaxTextRunes); err != nil {
		t.Errorf("text over lines: %v", err)
	}
	if _, err := validText("circumstances", "bell\a", MaxTextRunes); err == nil {
		t.Error("a control character was accepted")
	}
	if _, err := validText("circumstances", strings.Repeat("a", MaxTextRunes+1), MaxTextRunes); err == nil {
		t.Error("text too long was accepted")
	}
}

func TestValidEmail(t *testing.T) {
	for in, want := range map[string]string{"": "", " privacy@example.ca ": "privacy@example.ca"} {
		if got, err := validEmail(in); err != nil || got != want {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"not an address", "Privacy <privacy@example.ca>", "a@b@c"} {
		if _, err := validEmail(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestValidSet(t *testing.T) {
	got, err := validSet("information", []string{"health", "names", "health"}, Informations)
	if err != nil || !slices.Equal(got, []string{"names", "health"}) {
		t.Errorf("set = %v, %v", got, err)
	}
	if got, err := validSet("information", nil, Informations); err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty set = %#v, %v", got, err)
	}
	if _, err := validSet("information", []string{"shoe_size"}, Informations); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

func TestDays(t *testing.T) {
	day := func(y int, m time.Month, d int) *time.Time {
		t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		return &t
	}
	if err := validDay("discovered_on", day(1999, 12, 31)); err == nil {
		t.Error("1999 was accepted")
	}
	if err := validPeriod(day(2026, 12, 10), day(2026, 12, 9)); err == nil {
		t.Error("a period ending before it starts was accepted")
	}
	if err := validPeriod(day(2026, 12, 9), day(2026, 12, 9)); err != nil {
		t.Errorf("a one-day period: %v", err)
	}
	if err := validPeriod(nil, day(2026, 12, 9)); err != nil {
		t.Errorf("an open start: %v", err)
	}
}

func TestMissing(t *testing.T) {
	yes, no := true, false
	federal, none := "federal", "none"
	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		b    Breach
		want []string
	}{
		"undecided":             {Breach{}, []string{"real_risk"}},
		"no real risk":          {Breach{RealRisk: &no}, nil},
		"real risk, nothing":    {Breach{RealRisk: &yes}, []string{"commissioner", "people_notified_on"}},
		"reported, not told":    {Breach{RealRisk: &yes, Commissioner: &federal, CommissionerReportedOn: &today}, []string{"people_notified_on"}},
		"commissioner, no day":  {Breach{RealRisk: &yes, Commissioner: &federal, PeopleNotifiedOn: &today}, []string{"commissioner_reported_on"}},
		"no commissioner, told": {Breach{RealRisk: &yes, Commissioner: &none, PeopleNotifiedOn: &today}, nil},
		"all done":              {Breach{RealRisk: &yes, Commissioner: &federal, CommissionerReportedOn: &today, PeopleNotifiedOn: &today}, nil},
	} {
		if got := Missing(c.b); !slices.Equal(got, c.want) {
			t.Errorf("%s: missing %v, want %v", name, got, c.want)
		}
	}
}

func TestEveryFieldBelongsToAPart(t *testing.T) {
	for _, f := range Clearable {
		if partOf[f] == "" {
			t.Errorf("%s has no part", f)
		}
	}
	for f, p := range partOf {
		if !slices.Contains(parts, p) {
			t.Errorf("%s belongs to unknown part %s", f, p)
		}
	}
}

// TestValuesMatchTheContract keeps the module's lists of values, which the
// database also checks, in step with the API's enums.
func TestValuesMatchTheContract(t *testing.T) {
	check := func(name string, values []string, valid func(string) bool) {
		t.Helper()
		for _, v := range values {
			if !valid(v) {
				t.Errorf("%s %q is not in the contract", name, v)
			}
		}
	}
	check("information", Informations, func(v string) bool { return oapi.BreachInformation(v).Valid() })
	check("answer", Answers, func(v string) bool { return oapi.BreachAnswer(v).Valid() })
	check("level", Levels, func(v string) bool { return oapi.BreachLevel(v).Valid() })
	check("commissioner", Commissioners, func(v string) bool { return oapi.BreachCommissioner(v).Valid() })
	check("notified_how", NotifiedHows, func(v string) bool { return oapi.BreachNotifiedHow(v).Valid() })
	check("clearable", Clearable, func(v string) bool { return oapi.BreachClearableField(v).Valid() })
	check("part", parts, func(v string) bool { return oapi.BreachPart(v).Valid() })
	// And the other way: every value in the contract is one the module knows.
	for _, v := range []oapi.BreachInformation{oapi.BreachInformationAddresses, oapi.BreachInformationCaseNotes,
		oapi.BreachInformationContactDetails, oapi.BreachInformationDatesOfBirth, oapi.BreachInformationDonations,
		oapi.BreachInformationFinancial, oapi.BreachInformationGovernmentId, oapi.BreachInformationHealth,
		oapi.BreachInformationNames, oapi.BreachInformationOther} {
		if !slices.Contains(Informations, string(v)) {
			t.Errorf("the contract's information %q is unknown here", v)
		}
	}
	if len(Commissioners) != 6 || len(NotifiedHows) != 5 || len(Clearable) != 13 {
		t.Error("a list of values changed: change the contract and the migration too")
	}
}
