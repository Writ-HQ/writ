package contacts

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nyaruka/phonenumbers"
)

const (
	maxNameRunes       = 100
	maxEmailBytes      = 320
	maxPhoneInputRunes = 50
	maxTagNameRunes    = 50
	maxQueryRunes      = 200
	maxLine1Runes      = 200
	maxLine2Runes      = 200
	maxCityRunes       = 100
	maxRegionRunes     = 100
	maxPostalRunes     = 20
	// Canadian numbers may be typed without the country code.
	defaultPhoneRegion = "CA"
	defaultCountry     = "CA"
)

// provinces are the Canadian province and territory codes, as the
// database's households_canadian_address check lists them.
var provinces = map[string]bool{
	"AB": true, "BC": true, "MB": true, "NB": true, "NL": true, "NS": true, "NT": true,
	"NU": true, "ON": true, "PE": true, "QC": true, "SK": true, "YT": true,
}

// A Canadian postal code without its space. The first letter is never D,
// F, I, O, Q, U, W or Z, and the others never D, F, I, O, Q or U.
var canadianPostalCode = regexp.MustCompile(`^[ABCEGHJ-NPRSTVXY][0-9][ABCEGHJ-NPRSTV-Z][0-9][ABCEGHJ-NPRSTV-Z][0-9]$`)

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

func invalid(field, format string, args ...any) *InvalidError {
	return &InvalidError{Field: field, Message: fmt.Sprintf(format, args...)}
}

func required(field string) *InvalidError {
	return &InvalidError{Field: field, Required: true, Message: field + " is required."}
}

// cleanText trims spaces and checks the length in characters and that the
// text is valid UTF-8 without control characters. min is 0 or 1.
func cleanText(field, value string, minRunes, maxRunes int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" && minRunes > 0 {
		return "", required(field)
	}
	if !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
		return "", invalid(field, "%s contains characters that are not allowed.", field)
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return "", invalid(field, "%s must be at most %d characters.", field, maxRunes)
	}
	return value, nil
}

func validName(field, name string) (string, error) {
	return cleanText(field, name, 0, maxNameRunes)
}

func validLanguage(field string, language Language) error {
	switch language {
	case LanguageUnknown, LanguageEnglish, LanguageFrench:
		return nil
	default:
		return invalid(field, "%s must be en, fr or unknown.", field)
	}
}

// validEmails checks a list of addresses: at most MaxEmails, each one
// address with one @, no two the same ignoring case. It returns them
// trimmed, in the same order.
func validEmails(emails []string) ([]string, error) {
	if len(emails) > MaxEmails {
		return nil, invalid("emails", "A person can have at most %d email addresses.", MaxEmails)
	}
	out := make([]string, 0, len(emails))
	seen := make(map[string]bool, len(emails))
	for i, email := range emails {
		field := fmt.Sprintf("emails[%d]", i)
		email = strings.TrimSpace(email)
		if email == "" {
			return nil, required(field)
		}
		local, domain, found := strings.Cut(email, "@")
		if len(email) > maxEmailBytes || !utf8.ValidString(email) || !found || local == "" || domain == "" ||
			strings.Contains(domain, "@") ||
			strings.ContainsFunc(email, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return nil, invalid(field, "%s must be one address, with one @, of at most %d characters.", field, maxEmailBytes)
		}
		key := strings.ToLower(email)
		if seen[key] {
			return nil, invalid(field, "%s repeats an address already in the list.", field)
		}
		seen[key] = true
		out = append(out, email)
	}
	return out, nil
}

// PhoneInput is a phone number as typed.
type PhoneInput struct {
	Number string
	// Kind is PhoneOther when empty.
	Kind PhoneKind
}

// validPhones checks a list of numbers: at most MaxPhones, each a real
// number, no two the same. Canadian numbers may leave out the country
// code. It returns them in E.164 form, in the same order.
func validPhones(phones []PhoneInput) ([]Phone, error) {
	if len(phones) > MaxPhones {
		return nil, invalid("phones", "A person can have at most %d phone numbers.", MaxPhones)
	}
	out := make([]Phone, 0, len(phones))
	seen := make(map[string]bool, len(phones))
	for i, p := range phones {
		field := fmt.Sprintf("phones[%d]", i)
		number, err := validPhone(field+".number", p.Number)
		if err != nil {
			return nil, err
		}
		kind := p.Kind
		switch kind {
		case "":
			kind = PhoneOther
		case PhoneMobile, PhoneHome, PhoneWork, PhoneOther:
		default:
			return nil, invalid(field+".kind", "%s.kind must be mobile, home, work or other.", field)
		}
		if seen[number] {
			return nil, invalid(field+".number", "%s repeats a number already in the list.", field)
		}
		seen[number] = true
		out = append(out, Phone{Number: number, Kind: kind})
	}
	return out, nil
}

func validPhone(field, number string) (string, error) {
	number, err := cleanText(field, number, 1, maxPhoneInputRunes)
	if err != nil {
		return "", err
	}
	parsed, err := phonenumbers.Parse(number, defaultPhoneRegion)
	if err != nil || !phonenumbers.IsValidNumber(parsed) {
		return "", invalid(field, "%s is not a phone number. Numbers outside Canada and the US start with + and the country code.", field)
	}
	return phonenumbers.Format(parsed, phonenumbers.E164), nil
}

// validAddress checks and normalises an address. In Canada, the default
// country, the region must be a province or territory code and the postal
// code, if given, a Canadian one; both are returned in upper case, the
// postal code as "A1A 1A1".
func validAddress(field string, a Address) (Address, error) {
	var err error
	if a.Line1, err = cleanText(field+".line1", a.Line1, 1, maxLine1Runes); err != nil {
		return Address{}, err
	}
	if a.Line2, err = cleanText(field+".line2", a.Line2, 0, maxLine2Runes); err != nil {
		return Address{}, err
	}
	if a.City, err = cleanText(field+".city", a.City, 1, maxCityRunes); err != nil {
		return Address{}, err
	}
	if a.Region, err = cleanText(field+".region", a.Region, 0, maxRegionRunes); err != nil {
		return Address{}, err
	}
	if a.PostalCode, err = cleanText(field+".postal_code", a.PostalCode, 0, maxPostalRunes); err != nil {
		return Address{}, err
	}
	a.Country = strings.ToUpper(strings.TrimSpace(a.Country))
	if a.Country == "" {
		a.Country = defaultCountry
	}
	if !countryCode.MatchString(a.Country) {
		return Address{}, invalid(field+".country", "%s.country must be a two-letter country code.", field)
	}
	if a.Country != "CA" {
		return a, nil
	}

	a.Region = strings.ToUpper(a.Region)
	if a.Region == "" {
		return Address{}, required(field + ".region")
	}
	if !provinces[a.Region] {
		return Address{}, invalid(field+".region", "%s.region must be a Canadian province or territory code, such as ON or QC.", field)
	}
	if a.PostalCode != "" {
		code := strings.ToUpper(strings.ReplaceAll(a.PostalCode, " ", ""))
		if !canadianPostalCode.MatchString(code) {
			return Address{}, invalid(field+".postal_code", "%s.postal_code must be a Canadian postal code, such as A1A 1A1.", field)
		}
		a.PostalCode = code[:3] + " " + code[3:]
	}
	return a, nil
}

// addressKey is the form in which two addresses are the same household:
// each part in lower case, apostrophes and periods dropped, and every run
// of anything else but letters and digits made one space. "100 Example
// St., St. John's" and "100 example st, St Johns" match; abbreviations
// ("Street" and "St") do not.
func addressKey(a Address) string {
	parts := []string{a.Country, a.Region, a.PostalCode, a.Line1, a.Line2, a.City}
	for i, part := range parts {
		parts[i] = keyPart(part)
	}
	return strings.Join(parts, "|")
}

func keyPart(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		switch {
		case strings.ContainsRune(".'’ʼ", r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return b.String()
}

func validTagName(name string) (string, error) {
	return cleanText("name", name, 1, maxTagNameRunes)
}

// searchPatterns turns search text into the LIKE patterns ListPeople
// takes: pattern for names and email addresses, and phonePattern for
// phone numbers, set only when the text is made of what a phone number is
// typed with and has at least three digits.
func searchPatterns(query string) (pattern, phonePattern string, err error) {
	query, err = cleanText("query", query, 1, maxQueryRunes)
	if err != nil {
		return "", "", err
	}
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(query))
	pattern = "%" + escaped + "%"

	digits := 0
	phoneLike := !strings.ContainsFunc(query, func(r rune) bool {
		if r >= '0' && r <= '9' {
			digits++
			return false
		}
		return !strings.ContainsRune("+-.() ", r)
	})
	if phoneLike && digits >= 3 {
		var b strings.Builder
		for _, r := range query {
			if r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		phonePattern = "%" + b.String() + "%"
	}
	return pattern, phonePattern, nil
}
