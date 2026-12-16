package geo

import "testing"

func TestParseLine1(t *testing.T) {
	cases := []struct {
		line, number, street string
		n                    int
		ok                   bool
	}{
		{"100 Main Street", "100", "main st", 100, true},
		{"100 MAIN ST.", "100", "main st", 100, true},
		{"Apt 4, 345 Main Street", "345", "main st", 345, true},
		{"345 Main Street, Unit 12B", "345", "main st", 345, true},
		{"12-345 Elm Ave", "345", "elm av", 345, true},
		{"12A Elm Avenue", "12A", "elm av", 12, true},
		{"12 E Main St", "12", "e main st", 12, true},
		{"1200 boul. Saint-Laurent", "1200", "saint laurent bd", 1200, true},
		{"1200 St. Laurent Blvd", "1200", "saint laurent bd", 1200, true},
		{"55 rue Principale", "55", "principale rue", 55, true},
		{"8 Montée Saint-Michel, app. 2", "8", "saint michel mtee", 8, true},
		{"7 Queen St W", "7", "queen st w", 7, true},
		{"007 Ridge Rd", "7", "ridge rd", 7, true},
		{"PO Box 12", "", "", 0, false},
		{"Main Street", "", "", 0, false},
		{"42", "", "", 0, false},
	}
	for _, c := range cases {
		number, n, street, ok := ParseLine1(c.line)
		if ok != c.ok || number != c.number || n != c.n || street != c.street {
			t.Errorf("ParseLine1(%q) = %q, %d, %q, %v; want %q, %d, %q, %v", c.line, number, n, street, ok, c.number, c.n, c.street, c.ok)
		}
	}
}

func TestStreetKeysMeet(t *testing.T) {
	pairs := [][2]string{
		{"Main Street", "MAIN ST."},
		{"St. Laurent Blvd", "boulevard Saint-Laurent"},
		{"Ste-Catherine Street West", "rue Sainte-Catherine ouest"},
		{"Bank St", "Bank Street"},
	}
	for _, p := range pairs {
		a, b := StreetKey(p[0]), StreetKey(p[1])
		if p[0] == "Ste-Catherine Street West" {
			// English and French name the type differently (street, rue):
			// they do not meet, and the nearest-number step and the postal
			// area are what place them.
			if a == b {
				t.Errorf("StreetKey(%q) = StreetKey(%q) = %q; types differ", p[0], p[1], a)
			}
			continue
		}
		if a != b {
			t.Errorf("StreetKey(%q) = %q, StreetKey(%q) = %q; want equal", p[0], a, p[1], b)
		}
	}
}

func TestMunicipalityKey(t *testing.T) {
	cases := map[string]string{
		"St. John's":         "saint johns",
		"Saint Johns":        "saint johns",
		"Montréal":           "montreal",
		"Ste-Anne-des-Monts": "sainte anne des monts", //nolint:misspell // a French place name
		"Trois-Rivières":     "trois rivieres",
		"  OTTAWA ":          "ottawa",
	}
	for in, want := range cases {
		if got := MunicipalityKey(in); got != want {
			t.Errorf("MunicipalityKey(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestFSA(t *testing.T) {
	cases := map[string]string{"K1A 0B1": "K1A", "k1a0b1": "K1A", "90210": "", "": "", "1A1": ""}
	for in, want := range cases {
		if got := FSA(in); got != want {
			t.Errorf("FSA(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestPostalCode(t *testing.T) {
	cases := map[string]string{
		"K1A 0B1": "K1A 0B1", "k1a0b1": "K1A 0B1", " v8w 1a1 ": "V8W 1A1",
		// As some rows of Statistics Canada's addresses have them.
		"V8W1AA": "", "B3H 4R": "", "B3H-4R2": "", "K1A 0B12": "", "90210": "", "": "",
	}
	for in, want := range cases {
		if got := PostalCode(in); got != want {
			t.Errorf("PostalCode(%q) = %q; want %q", in, got, want)
		}
	}
}
