package petitions

import (
	"errors"
	"testing"
	"time"
)

func TestPostalCode(t *testing.T) {
	for typed, want := range map[string]string{
		"k1a0b1":     "K1A 0B1",
		" K1A  0B1 ": "K1A 0B1",
		"h2x 1y4":    "H2X 1Y4",
		"90210":      "90210",
		"sw1a 1aa":   "SW1A 1AA",
		"75008":      "75008",
		"1234-567":   "1234-567",
	} {
		if got, err := PostalCode(typed); err != nil || got != want {
			t.Errorf("PostalCode(%q) = %q, %v; want %q", typed, got, err, want)
		}
	}
	for _, bad := range []string{"", "  ", "K1", "K1A 0B1!", "-K1A", "K1A-", "ABCDEFGHIJK", "été 123"} {
		_, err := PostalCode(bad)
		var inv *InvalidError
		if !errors.As(err, &inv) || inv.Field != "postal_code" {
			t.Errorf("PostalCode(%q) err = %v", bad, err)
		}
	}
}

func TestStatusOf(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Minute), now.Add(time.Minute)
	for _, c := range []struct {
		stored   string
		closesAt *time.Time
		want     Status
	}{
		{"draft", &past, Draft},
		{"open", nil, Open},
		{"open", &future, Open},
		{"open", &past, Closed},
		{"open", &now, Closed},
		{"closed", &future, Closed},
	} {
		if got := statusOf(c.stored, c.closesAt, now); got != c.want {
			t.Errorf("statusOf(%s, %v) = %s, want %s", c.stored, c.closesAt, got, c.want)
		}
	}
}

func TestValidInput(t *testing.T) {
	in := Input{Text: Text{TitleEN: new("  "), TitleFR: new(" Pétition "), StatementFR: "  Texte  "}}
	if err := validInput(&in); err != nil {
		t.Fatal(err)
	}
	if in.TitleEN != nil || *in.TitleFR != "Pétition" || in.StatementFR != "Texte" || in.TagIDs == nil {
		t.Errorf("trimmed = %+v", in)
	}
	same := in.Text
	if !sameText(same, in.Text) || sameText(Text{TitleFR: new("Autre")}, in.Text) {
		t.Error("sameText")
	}
	var inv *InvalidError
	if err := validInput(&Input{}); !errors.As(err, &inv) || inv.Field != "title_en" || !inv.Required {
		t.Errorf("no title: %v", err)
	}
}
