package geo

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Key is an address in the form the geocoder matches on. The same code
// makes the keys of the reference data (cmd/geodata) and of a household's
// address, so that "100 Main Street" and "100 MAIN ST." meet.
type Key struct {
	// Province is the two-letter code: AB, BC ... YT.
	Province string
	// Municipality is the city or town as a key: "saint johns".
	Municipality string
	// Street is the street name, type and direction as a key: "main st",
	// "rue principale", "saint laurent bd". Empty when none was found.
	Street string
	// Number is the civic number in upper case: "12A". Empty when none.
	Number string
	// NumberInt is the number's leading digits: 12.
	NumberInt int
	// FSA is the postal code's first three characters, when known: "K1A".
	FSA string
}

// Provinces are the codes a Canadian address may have.
var provinces = map[string]bool{
	"AB": true, "BC": true, "MB": true, "NB": true, "NL": true, "NS": true, "NT": true,
	"NU": true, "ON": true, "PE": true, "QC": true, "SK": true, "YT": true,
}

// ValidProvince says whether code is a province or territory code.
func ValidProvince(code string) bool { return provinces[code] }

// streetWords gives each way of writing a street type or direction one
// form, in English and French. A word not here is kept as it is.
var streetWords = map[string]string{
	"street": "st", "st": "st", "str": "st",
	"avenue": "av", "ave": "av", "av": "av",
	"road": "rd", "rd": "rd",
	"boulevard": "bd", "blvd": "bd", "boul": "bd", "bd": "bd", "bvd": "bd",
	"drive": "dr", "dr": "dr", "drv": "dr",
	"crescent": "cr", "cres": "cr", "cresc": "cr", "cr": "cr", "crt": "ct",
	"court": "ct", "ct": "ct",
	"place": "pl", "pl": "pl",
	"lane": "ln", "ln": "ln",
	"terrace": "tc", "terr": "tc", "tce": "tc", "ter": "tc",
	"circle": "ci", "cir": "ci", "circ": "ci",
	"highway": "hwy", "hwy": "hwy",
	"route": "rte", "rte": "rte",
	"parkway": "pky", "pkwy": "pky", "pky": "pky",
	"square": "sq", "sq": "sq",
	"trail": "trl", "trl": "trl",
	"way":  "way",
	"gate": "gt", "gt": "gt",
	"heights": "hts", "hts": "hts",
	"point": "pt", "pt": "pt",
	"concession": "conc", "conc": "conc",
	"chemin": "ch", "ch": "ch",
	"montee": "mtee", "mtee": "mtee",
	"rang":  "rang",
	"rue":   "rue",
	"north": "n", "n": "n", "nord": "n",
	"south": "s", "s": "s", "sud": "s",
	"east": "e", "e": "e", "est": "e",
	"west": "w", "w": "w", "ouest": "w", "o": "w",
	"northeast": "ne", "ne": "ne", "nordest": "ne",
	"northwest": "nw", "nw": "nw", "nordouest": "nw", "no": "nw",
	"southeast": "se", "se": "se", "sudest": "se",
	"southwest": "sw", "sw": "sw", "sudouest": "sw", "so": "sw",
}

// directions are the forms streetWords gives directions.
var directions = map[string]bool{"n": true, "s": true, "e": true, "w": true, "ne": true, "nw": true, "se": true, "sw": true}

// unitPattern finds a unit written with its word: "apt 4", "unit 12B",
// "suite 300", "app. 2", "bureau 5", "#7".
var unitPattern = regexp.MustCompile(`(?i)(?:^|[\s,])(?:apt|apartment|unit|suite|app|appt|appartement|bureau|logement|ste)\.?\s*#?\s*[0-9a-z]+\b|#\s*[0-9a-z]+\b`)

// unitDashNumber finds a unit before the number, joined by a dash: "12-345".
var unitDashNumber = regexp.MustCompile(`^\s*[0-9a-z]+\s*-\s*([0-9]+[a-z]?)\b`)

// leadingNumber finds the civic number: "345", "345A", "345 A" is not
// joined (a lone letter after a space is taken as part of the number only
// when the next word is not a street type).
var leadingNumber = regexp.MustCompile(`^\s*([0-9]+)\s*([a-z])?\b`)

// ParseLine1 splits an address's first line into its civic number and
// street key: "Apt 4, 345 Main Street" gives ("345", 345, "main st").
// ok is false when the line has no number at its start.
func ParseLine1(line string) (number string, numberInt int, street string, ok bool) {
	s := fold(line)
	s = unitPattern.ReplaceAllString(s, " ")
	s = strings.TrimLeft(s, " ,;")
	if m := unitDashNumber.FindStringSubmatch(s); m != nil {
		s = m[1] + " " + s[len(m[0]):]
	}
	m := leadingNumber.FindStringSubmatchIndex(s)
	if m == nil {
		return "", 0, "", false
	}
	digits := s[m[2]:m[3]]
	rest := s[m[1]:]
	letter := ""
	if m[4] >= 0 {
		letter = s[m[4]:m[5]]
		// "12 E Main" is 12, East Main; "12A Main" or "12 A Main" is 12A.
		if m[4] > m[3] && (streetWords[letter] != "" || letter == "o") {
			letter = ""
			rest = s[m[4]:]
		}
	}
	n, err := strconv.Atoi(digits)
	if err != nil {
		return "", 0, "", false
	}
	street = StreetKey(rest)
	if street == "" {
		return "", 0, "", false
	}
	return strings.ToUpper(strings.TrimLeft(digits, "0")+letter) + zeroIf(digits), n, street, true
}

// zeroIf keeps a number made only of zeros as "0".
func zeroIf(digits string) string {
	if strings.TrimLeft(digits, "0") == "" {
		return "0"
	}
	return ""
}

// StreetKey is a street name as a key: lower case, accents and punctuation
// gone, types and directions in one form, "St" before a name read as
// Saint. "St. Laurent Blvd" and "boul. Saint-Laurent" both give
// "saint laurent bd"; "Main Street" gives "main st".
func StreetKey(street string) string {
	words := tokens(fold(street))
	out := make([]string, 0, len(words))
	for i, w := range words {
		switch {
		case w == "ste" && i < len(words)-1:
			out = append(out, "sainte")
		case (w == "st" || w == "saint") && i < len(words)-1 && !onlyDirectionsAfter(words, i):
			out = append(out, "saint")
		case streetWords[w] != "":
			out = append(out, streetWords[w])
		default:
			out = append(out, w)
		}
	}
	// French names put the type first ("rue Principale", "boul.
	// Saint-Laurent"); English ones last. Moving a leading type to the
	// end makes "Saint-Laurent Blvd" and "boul. Saint-Laurent" meet.
	if len(out) > 1 && isType(out[0]) && !isType(out[1]) {
		out = append(out[1:], out[0])
	}
	return strings.Join(out, " ")
}

// isType says whether a key word is a street type rather than a name or
// a direction.
func isType(w string) bool {
	v, ok := streetWords[w]
	return ok && v == w && !directions[w]
}

func onlyDirectionsAfter(words []string, i int) bool {
	for _, w := range words[i+1:] {
		if !directions[streetWords[w]] {
			return false
		}
	}
	return true
}

// MunicipalityKey is a city or town as a key: "St. John's" and "Saint
// Johns" give "saint johns"; "Montréal" gives "montreal".
func MunicipalityKey(city string) string {
	words := tokens(fold(city))
	for i, w := range words {
		switch {
		case w == "st" && i < len(words)-1:
			words[i] = "saint"
		case w == "ste" && i < len(words)-1:
			words[i] = "sainte"
		}
	}
	return strings.Join(words, " ")
}

// FSA is a postal code's first three characters, or "" when it is not a
// Canadian postal code.
func FSA(postalCode string) string {
	code := strings.ToUpper(strings.ReplaceAll(postalCode, " ", ""))
	if len(code) < 3 {
		return ""
	}
	fsa := code[:3]
	if fsa[0] < 'A' || fsa[0] > 'Z' || fsa[1] < '0' || fsa[1] > '9' || fsa[2] < 'A' || fsa[2] > 'Z' {
		return ""
	}
	return fsa
}

// PostalCode is a Canadian postal code as "K1A 0B1", or "" when s is not
// one: letter, digit, letter, then digit, letter, digit, with or without
// a space. Statistics Canada's addresses hold some that are not.
func PostalCode(s string) string {
	code := strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	if len(code) != 6 || FSA(code) == "" {
		return ""
	}
	if code[3] < '0' || code[3] > '9' || code[4] < 'A' || code[4] > 'Z' || code[5] < '0' || code[5] > '9' {
		return ""
	}
	return code[:3] + " " + code[3:]
}

// fold puts text in lower case without accents: "Montée Saint-Michel"
// becomes "montee saint-michel".
func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.ToLower(out)
}

// tokens splits folded text into words of letters and digits, dropping
// apostrophes and periods inside words ("john's" is "johns").
func tokens(s string) []string {
	var words []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			words = append(words, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		switch {
		case strings.ContainsRune(".'’ʼ", r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	return words
}
