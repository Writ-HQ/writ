package contacts

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func TestNameValidation(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"Alex", "Alex", true},
		{"  Alex  ", "Alex", true},
		{"", "", true}, // a name may be empty
		{"   ", "", true},
		{"Élise-Marie", "Élise-Marie", true},
		{strings.Repeat("é", 100), strings.Repeat("é", 100), true},
		{strings.Repeat("é", 101), "", false},
		{"Al\x00ex", "", false},
		{"Al\nex", "", false},
		{"\xff", "", false},
	}
	for _, tt := range tests {
		got, err := validName("first_name", tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("validName(%q) = %q, %v; want %q, ok=%v", tt.in, got, err, tt.want, tt.ok)
		}
		var invalidErr *InvalidError
		if err != nil && (!errors.As(err, &invalidErr) || invalidErr.Field != "first_name") {
			t.Errorf("validName(%q) error %v does not name the field", tt.in, err)
		}
	}
}

func TestEmailValidation(t *testing.T) {
	got, err := validEmails([]string{" alex@example.test ", "ALEX.WORK@example.test"})
	if err != nil || len(got) != 2 || got[0] != "alex@example.test" || got[1] != "ALEX.WORK@example.test" {
		t.Errorf("valid list = %q, %v", got, err)
	}
	if got, err := validEmails(nil); err != nil || len(got) != 0 {
		t.Errorf("empty list = %q, %v", got, err)
	}

	bad := map[string][]string{
		"emails[0]": {""},
		"emails[1]": {"alex@example.test", "no-at-sign"},
		"emails[2]": {"a@example.test", "b@example.test", "two@@example.test"},
		"emails":    {"1@example.test", "2@example.test", "3@example.test", "4@example.test", "5@example.test", "6@example.test"},
	}
	for field, list := range bad {
		_, err := validEmails(list)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != field {
			t.Errorf("validEmails(%q) = %v, want an error on %s", list, err, field)
		}
	}
	for _, email := range []string{"@example.test", "alex@", "al ex@example.test", "alex@exa\tmple.test", strings.Repeat("a", 315) + "@x.test"} {
		if _, err := validEmails([]string{email}); err == nil {
			t.Errorf("validEmails(%q) passed", email)
		}
	}
	// The same address twice, whatever the case, is refused, and the
	// message does not repeat it.
	_, err = validEmails([]string{"alex@example.test", "Alex@Example.test"})
	var invalidErr *InvalidError
	if !errors.As(err, &invalidErr) || invalidErr.Field != "emails[1]" || strings.Contains(invalidErr.Message, "alex") {
		t.Errorf("duplicate = %v", err)
	}
}

func TestPhoneValidation(t *testing.T) {
	got, err := validPhones([]PhoneInput{
		{Number: "613-555-0142", Kind: PhoneMobile},
		{Number: "(709) 555 0199"},
		{Number: "+44 20 7946 0958", Kind: PhoneWork},
		{Number: "1 416 555 0123", Kind: PhoneHome},
	})
	want := []Phone{
		{Number: "+16135550142", Kind: PhoneMobile},
		{Number: "+17095550199", Kind: PhoneOther},
		{Number: "+442079460958", Kind: PhoneWork},
		{Number: "+14165550123", Kind: PhoneHome},
	}
	if err != nil || len(got) != len(want) {
		t.Fatalf("validPhones = %v, %v", got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("phone %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	bad := []struct {
		list  []PhoneInput
		field string
	}{
		{[]PhoneInput{{Number: ""}}, "phones[0].number"},
		{[]PhoneInput{{Number: "not a number"}}, "phones[0].number"},
		{[]PhoneInput{{Number: "123"}}, "phones[0].number"},
		{[]PhoneInput{{Number: "613-555-0142"}, {Number: "+1 (613) 555-0142"}}, "phones[1].number"},
		{[]PhoneInput{{Number: "613-555-0142", Kind: "pager"}}, "phones[0].kind"},
		{make([]PhoneInput, MaxPhones+1), "phones"},
	}
	for _, tt := range bad {
		_, err := validPhones(tt.list)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("validPhones(%+v) = %v, want an error on %s", tt.list, err, tt.field)
		}
	}
}

func TestAddressValidation(t *testing.T) {
	got, err := validAddress("address", Address{
		Line1: " 100 Example Street ", Line2: "Apt 4", City: "St. John's", Region: "nl", PostalCode: "a1a1a1",
	})
	want := Address{Line1: "100 Example Street", Line2: "Apt 4", City: "St. John's", Region: "NL", PostalCode: "A1A 1A1", Country: "CA"}
	if err != nil || got != want {
		t.Errorf("Canadian address = %+v, %v; want %+v", got, err, want)
	}
	// Elsewhere, region and postal code are kept as written.
	got, err = validAddress("address", Address{Line1: "1 Example Road", City: "London", PostalCode: "SW1A 1AA", Country: "gb"})
	if err != nil || got.Country != "GB" || got.PostalCode != "SW1A 1AA" || got.Region != "" {
		t.Errorf("foreign address = %+v, %v", got, err)
	}

	bad := []struct {
		a     Address
		field string
	}{
		{Address{City: "Ottawa", Region: "ON"}, "address.line1"},
		{Address{Line1: "1 Example St", Region: "ON"}, "address.city"},
		{Address{Line1: "1 Example St", City: "Ottawa"}, "address.region"},
		{Address{Line1: "1 Example St", City: "Ottawa", Region: "XX"}, "address.region"},
		{Address{Line1: "1 Example St", City: "Ottawa", Region: "ON", PostalCode: "12345"}, "address.postal_code"},
		// D is never used in a Canadian postal code.
		{Address{Line1: "1 Example St", City: "Ottawa", Region: "ON", PostalCode: "D1A 1A1"}, "address.postal_code"},
		{Address{Line1: "1 Example St", City: "Ottawa", Country: "Canada"}, "address.country"},
		{Address{Line1: strings.Repeat("x", 201), City: "Ottawa", Region: "ON"}, "address.line1"},
	}
	for _, tt := range bad {
		_, err := validAddress("address", tt.a)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("validAddress(%+v) = %v, want an error on %s", tt.a, err, tt.field)
		}
	}
}

func TestAddressKey(t *testing.T) {
	a := Address{Line1: "100 Example St.", Line2: "Apt. 4", City: "St. John's", Region: "NL", PostalCode: "A1A 1A1", Country: "CA"}
	same := Address{Line1: "100  EXAMPLE st", Line2: "apt 4", City: "St Johns", Region: "NL", PostalCode: "A1A 1A1", Country: "CA"}
	if addressKey(a) != addressKey(same) {
		t.Errorf("%q and %q differ", addressKey(a), addressKey(same))
	}
	different := []Address{
		{Line1: "100 Example St", Line2: "Apt 5", City: "St Johns", Region: "NL", PostalCode: "A1A 1A1", Country: "CA"},
		{Line1: "100 Example St", Line2: "Apt 4", City: "St Johns", Region: "NL", Country: "CA"},
		{Line1: "100 Example St", Line2: "Apt 4", City: "Gander", Region: "NL", PostalCode: "A1A 1A1", Country: "CA"},
		// Accents count: not the same spelling.
		{Line1: "100 Exámple St", Line2: "Apt 4", City: "St Johns", Region: "NL", PostalCode: "A1A 1A1", Country: "CA"},
	}
	for _, d := range different {
		if addressKey(d) == addressKey(a) {
			t.Errorf("%+v has the same key as %+v", d, a)
		}
	}
	if got, want := addressKey(a), "ca|nl|a1a 1a1|100 example st|apt 4|st johns"; got != want {
		t.Errorf("addressKey = %q, want %q", got, want)
	}
}

func TestSearchPatterns(t *testing.T) {
	tests := []struct {
		query, pattern, phone string
	}{
		{"Moreau", "%moreau%", ""},
		{"  alex moreau ", "%alex moreau%", ""},
		{"50%_off\\", `%50\%\_off\\%`, ""},
		{"613-555", "%613-555%", "%613555%"},
		{"(613) 555 01", "%(613) 555 01%", "%61355501%"},
		{"+1 613", "%+1 613%", "%1613%"},
		{"12", "%12%", ""},           // too few digits for a phone
		{"apt 405", "%apt 405%", ""}, // letters: not a phone
	}
	for _, tt := range tests {
		pattern, phone, err := searchPatterns(tt.query)
		if err != nil || pattern != tt.pattern || phone != tt.phone {
			t.Errorf("searchPatterns(%q) = %q, %q, %v; want %q, %q", tt.query, pattern, phone, err, tt.pattern, tt.phone)
		}
	}
	for _, query := range []string{"", "   ", strings.Repeat("x", 201)} {
		if _, _, err := searchPatterns(query); err == nil {
			t.Errorf("searchPatterns(%q) passed", query)
		}
	}
}

func TestTagValidation(t *testing.T) {
	if got, err := validTagName("  Housing "); err != nil || got != "Housing" {
		t.Errorf("validTagName = %q, %v", got, err)
	}
	for _, name := range []string{"", "  ", strings.Repeat("x", 51), "a\tb"} {
		if _, err := validTagName(name); err == nil {
			t.Errorf("validTagName(%q) passed", name)
		}
	}

	id := uuid.New()
	if err := validTagIDs([]uuid.UUID{id, uuid.New()}); err != nil {
		t.Error(err)
	}
	var invalidErr *InvalidError
	if err := validTagIDs([]uuid.UUID{id, id}); !errors.As(err, &invalidErr) || invalidErr.Field != "tag_ids[1]" {
		t.Errorf("repeated tag = %v", err)
	}
	if err := validTagIDs(make([]uuid.UUID, MaxTags+1)); err == nil {
		t.Error("too many tags passed")
	}
}

func TestIdentifiable(t *testing.T) {
	if identifiable("", "", nil, nil) == nil {
		t.Error("a person with nothing passed")
	}
	for _, ok := range [][4]bool{{true}, {false, true}, {false, false, true}, {false, false, false, true}} {
		var first, last string
		var emails []string
		var phones []Phone
		if ok[0] {
			first = "Alex"
		}
		if ok[1] {
			last = "Moreau"
		}
		if ok[2] {
			emails = []string{"alex@example.test"}
		}
		if ok[3] {
			phones = []Phone{{Number: "+16135550142", Kind: PhoneMobile}}
		}
		if err := identifiable(first, last, emails, phones); err != nil {
			t.Errorf("identifiable(%v) = %v", ok, err)
		}
	}
}

func TestWhere(t *testing.T) {
	a := &Address{Line1: "1 Example St", City: "Ottawa", Region: "ON"}
	if _, err := validWhere(Where{Address: a, HouseholdID: uuid.New()}); err == nil {
		t.Error("address and household together passed")
	}
	w, err := validWhere(Where{Address: a})
	if err != nil || w.Address.Country != "CA" {
		t.Errorf("validWhere = %+v, %v", w, err)
	}
	if _, err := validWhere(Where{}); err != nil {
		t.Errorf("no household = %v", err)
	}
}

func TestCursor(t *testing.T) {
	id := uuid.New()
	got, err := decodeCursor(encodeCursor(id))
	if err != nil || got != id {
		t.Errorf("round trip = %v, %v", got, err)
	}
	if got, err := decodeCursor(""); err != nil || got != uuid.Nil {
		t.Errorf("first page = %v, %v", got, err)
	}
	for _, bad := range []string{"not base64!", "AAAA", encodeCursor(uuid.Nil)} {
		if _, err := decodeCursor(bad); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("decodeCursor(%q) = %v", bad, err)
		}
	}
}

func TestPageParams(t *testing.T) {
	cursor, limit := "abc", int32(10)
	if after, size, ok := pageParams(&cursor, &limit); !ok || after != "abc" || size != 10 {
		t.Errorf("pageParams = %q, %d, %v", after, size, ok)
	}
	if _, size, ok := pageParams(nil, nil); !ok || size != 0 {
		t.Errorf("defaults = %d, %v", size, ok)
	}
	for _, l := range []int32{0, -1, MaxPageSize + 1} {
		if _, _, ok := pageParams(nil, &l); ok {
			t.Errorf("limit %d passed", l)
		}
	}
	if pageSize(0) != DefaultPageSize || pageSize(1000) != MaxPageSize || pageSize(7) != 7 {
		t.Error("pageSize")
	}
}

// The contract's enums and this package's values agree.
func TestEnumsMatchTheContract(t *testing.T) {
	for _, l := range []oapi.PersonLanguage{oapi.PersonLanguageEn, oapi.PersonLanguageFr, oapi.PersonLanguageUnknown} {
		got, ok := fromAPILanguage(l)
		if !ok || toAPILanguage(got) != l {
			t.Errorf("language %q does not round-trip", l)
		}
	}
	if _, ok := fromAPILanguage("de"); ok {
		t.Error("an unknown language was accepted")
	}
	for _, k := range []oapi.PhoneKind{oapi.PhoneKindMobile, oapi.PhoneKindHome, oapi.PhoneKindWork, oapi.PhoneKindOther} {
		if _, err := validPhones([]PhoneInput{{Number: "613-555-0142", Kind: PhoneKind(k)}}); err != nil {
			t.Errorf("phone kind %q refused: %v", k, err)
		}
	}
}

func TestConsentValidation(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ok := ConsentInput{Channel: ChannelEmail, Status: OptedIn, Source: SourceSignupForm, Note: "  Open house form  "}
	got, err := validConsent(ok, now)
	if err != nil || got.Note != "Open house form" || got.OccurredAt == nil || !got.OccurredAt.Equal(now) {
		t.Errorf("validConsent = %+v, %v", got, err)
	}
	earlier := now.Add(-48 * time.Hour)
	if got, err := validConsent(ConsentInput{Channel: ChannelMail, Status: OptedOut, Source: SourceLetter, OccurredAt: &earlier}, now); err != nil || !got.OccurredAt.Equal(earlier) {
		t.Errorf("backdated = %+v, %v", got, err)
	}

	later := now.Add(time.Hour)
	tests := []struct {
		in    ConsentInput
		field string
	}{
		{ConsentInput{Status: OptedIn, Source: SourceEmail}, "channel"},
		{ConsentInput{Channel: "fax", Status: OptedIn, Source: SourceEmail}, "channel"},
		{ConsentInput{Channel: ChannelSMS, Source: SourceEmail}, "status"},
		{ConsentInput{Channel: ChannelSMS, Status: "maybe", Source: SourceEmail}, "status"},
		{ConsentInput{Channel: ChannelSMS, Status: OptedIn}, "source"},
		// Writ records these itself; a client may not claim them.
		{ConsentInput{Channel: ChannelSMS, Status: OptedIn, Source: SourceImport}, "source"},
		{ConsentInput{Channel: ChannelEmail, Status: OptedOut, Source: SourceUnsubscribeLink}, "source"},
		{ConsentInput{Channel: ChannelSMS, Status: OptedIn, Source: SourceEmail, Note: strings.Repeat("x", 501)}, "note"},
		{ConsentInput{Channel: ChannelSMS, Status: OptedIn, Source: SourceEmail, OccurredAt: &later}, "occurred_at"},
	}
	for _, tt := range tests {
		_, err := validConsent(tt.in, now)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("validConsent(%+v) = %v, want an error on %s", tt.in, err, tt.field)
		}
	}
}

func TestConsentMatchesTheContract(t *testing.T) {
	for _, ch := range Channels {
		if c := toAPIConsent(Consent{ch: OptedIn}); c.Email == "" || c.Sms == "" || c.Phone == "" || c.Mail == "" {
			t.Errorf("channel %s: %+v has an empty field", ch, c)
		}
	}
	all := toAPIConsent(Consent{ChannelEmail: OptedIn, ChannelSMS: OptedOut, ChannelPhone: NotAsked, ChannelMail: OptedIn})
	if all.Email != oapi.OptedIn || all.Sms != oapi.OptedOut || all.Phone != oapi.NotAsked || all.Mail != oapi.OptedIn {
		t.Errorf("toAPIConsent = %+v", all)
	}
	// A missing channel is not_asked.
	if c := toAPIConsent(nil); c.Email != oapi.NotAsked {
		t.Errorf("empty consent = %+v", c)
	}
}

func TestFieldValueValidation(t *testing.T) {
	options := []string{"Morning", "Afternoon"}
	ok := []struct {
		kind FieldKind
		in   string
		want string
	}{
		{FieldText, `"  Prefers French  "`, `"Prefers French"`},
		{FieldText, `""`, ""}, // empty clears
		{FieldText, `null`, ""},
		{FieldNumber, `42`, `42`},
		{FieldNumber, `-3.5`, `-3.5`},
		{FieldDate, `"1950-02-28"`, `"1950-02-28"`},
		{FieldYesNo, `true`, `true`},
		{FieldYesNo, `false`, `false`},
		{FieldChoice, `"morning"`, `"Morning"`}, // stored as the option is written
		{FieldChoice, `null`, ""},
	}
	for _, tt := range ok {
		got, err := validFieldValue("fields.x", tt.kind, options, json.RawMessage(tt.in))
		if err != nil || string(got) != tt.want {
			t.Errorf("%s %s = %s, %v; want %s", tt.kind, tt.in, got, err, tt.want)
		}
	}
	bad := []struct {
		kind FieldKind
		in   string
	}{
		{FieldText, `42`},
		{FieldText, `"` + strings.Repeat("x", 1001) + `"`},
		{FieldNumber, `"42"`},
		{FieldNumber, `true`},
		{FieldDate, `"28/02/1950"`},
		{FieldDate, `"1950-02-30"`},
		{FieldDate, `"1650-01-01"`},
		{FieldYesNo, `"yes"`},
		{FieldChoice, `"Night"`},
		{FieldChoice, `1`},
		{FieldText, `["a"]`},
		{FieldText, `{"a": 1}`},
	}
	for _, tt := range bad {
		_, err := validFieldValue("fields.x", tt.kind, options, json.RawMessage(tt.in))
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != "fields.x" {
			t.Errorf("%s %s = %v, want an error on fields.x", tt.kind, tt.in, err)
		}
	}
}

func TestFieldOptions(t *testing.T) {
	if got, err := validOptions(FieldChoice, []string{" Morning ", "Evening"}); err != nil || !slices.Equal(got, []string{"Morning", "Evening"}) {
		t.Errorf("options = %v, %v", got, err)
	}
	if got, err := validOptions(FieldText, nil); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no options = %v, %v", got, err)
	}
	for _, tt := range []struct {
		kind    FieldKind
		options []string
		field   string
	}{
		{FieldText, []string{"a"}, "options"},
		{FieldChoice, nil, "options"},
		{FieldChoice, []string{"a", "A"}, "options[1]"},
		{FieldChoice, []string{""}, "options[0]"},
		{FieldChoice, make([]string, maxOptions+1), "options"},
	} {
		_, err := validOptions(tt.kind, tt.options)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("validOptions(%s, %q) = %v, want an error on %s", tt.kind, tt.options, err, tt.field)
		}
	}
	if got := missing([]string{"a", "b", "c"}, []string{"c", "a", "d"}); !slices.Equal(got, []string{"b"}) {
		t.Errorf("missing = %v", got)
	}
}

func TestFieldValuesFromTheAPI(t *testing.T) {
	id := uuid.New()
	got, err := fromAPIFieldValues(&oapi.FieldValuesInput{id.String(): "x", uuid.NewString(): nil})
	if err != nil || len(got) != 2 || string(got[id]) != `"x"` {
		t.Errorf("fromAPIFieldValues = %v, %v", got, err)
	}
	if _, err := fromAPIFieldValues(&oapi.FieldValuesInput{"not-an-id": "x"}); err == nil {
		t.Error("a key that is not an id passed")
	}
	if got, err := fromAPIFieldValues(nil); err != nil || got != nil {
		t.Errorf("nil = %v, %v", got, err)
	}
}

func TestListFilterValidation(t *testing.T) {
	ctx := t.Context()
	// Parts that need no tags or fields are checked without the database.
	yes := true
	encoded, err := validListFilter(ctx, nil, ListFilter{
		Language: "fr", City: "  Lakeview ", PostalPrefix: " k1a ", HasEmail: &yes,
		Consent: &ConsentCondition{Channel: ChannelEmail, Status: OptedIn},
	})
	if err != nil {
		t.Fatal(err)
	}
	var f ListFilter
	if err := json.Unmarshal(encoded, &f); err != nil {
		t.Fatal(err)
	}
	if f.City != "Lakeview" || f.PostalPrefix != "K1A" || f.Language != "fr" || f.HasEmail == nil || !*f.HasEmail ||
		f.TagIDs != nil || f.Fields != nil {
		t.Errorf("normalised = %+v", f)
	}
	if empty, err := validListFilter(ctx, nil, ListFilter{}); err != nil || string(empty) != "{}" {
		t.Errorf("empty filter = %s, %v", empty, err)
	}

	for _, tt := range []struct {
		f     ListFilter
		field string
	}{
		{ListFilter{Language: "de"}, "filter.language"},
		{ListFilter{Consent: &ConsentCondition{Channel: "fax", Status: OptedIn}}, "filter.consent.channel"},
		{ListFilter{Consent: &ConsentCondition{Channel: ChannelSMS, Status: "maybe"}}, "filter.consent.status"},
		{ListFilter{PostalPrefix: "K1A%"}, "filter.postal_prefix"},
		{ListFilter{PostalPrefix: "K1A0B1X"}, "filter.postal_prefix"},
		{ListFilter{City: strings.Repeat("x", 101)}, "filter.city"},
		{ListFilter{TagIDs: make([]uuid.UUID, maxFilterTags+1)}, "filter.tag_ids"},
		{ListFilter{Fields: make([]FieldCondition, maxFilterFields+1)}, "filter.fields"},
	} {
		_, err := validListFilter(ctx, nil, tt.f)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != tt.field {
			t.Errorf("validListFilter(%+v) = %v, want an error on %s", tt.f, err, tt.field)
		}
	}
	id := uuid.New()
	if _, err := validListFilter(ctx, nil, ListFilter{TagIDs: []uuid.UUID{id, id}}); err == nil {
		t.Error("a repeated tag passed")
	}
}

func TestFilterParams(t *testing.T) {
	no := false
	tag := uuid.New()
	p, err := filterParams(ListFilter{
		TagIDs: []uuid.UUID{tag}, Language: "unknown", City: "Lakeview", PostalPrefix: "K1A", HasPhone: &no,
		Consent: &ConsentCondition{Channel: ChannelMail, Status: NotAsked},
		Fields:  []FieldCondition{{FieldID: tag, Value: json.RawMessage(`"Ward 7"`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.TagIds) != 1 || !p.FilterLanguage || p.Language != nil || *p.City != "Lakeview" || *p.PostalPrefix != "K1A" ||
		*p.ConsentChannel != "mail" || *p.ConsentStatus != "not_asked" || !p.HasPhone.Valid || p.HasPhone.Bool ||
		p.HasEmail.Valid || !strings.Contains(string(p.FieldConditions), `"Ward 7"`) {
		t.Errorf("params = %+v", p)
	}
	fr, _ := filterParams(ListFilter{Language: "fr"})
	if !fr.FilterLanguage || fr.Language == nil || *fr.Language != "fr" {
		t.Errorf("fr = %+v", fr)
	}
	// The empty filter sets nothing.
	if none, _ := filterParams(ListFilter{}); none.TagIds != nil || none.FilterLanguage || none.City != nil ||
		none.FieldConditions != nil || none.HasEmail.Valid || none.ConsentChannel != nil {
		t.Errorf("empty = %+v", none)
	}
}

func TestMergeHelpers(t *testing.T) {
	if got := unionFold([]string{"a@example.test", "b@example.test"}, []string{"A@EXAMPLE.TEST", "c@example.test"}); !slices.Equal(got,
		[]string{"a@example.test", "b@example.test", "c@example.test"}) {
		t.Errorf("unionFold = %v", got)
	}
	phones := []Phone{{Number: "+16135550101", Kind: PhoneHome}}
	if !containsNumber(phones, "+16135550101") || containsNumber(phones, "+16135550102") {
		t.Error("containsNumber")
	}
	for _, r := range []Reason{ReasonEmail, ReasonPhone, ReasonName, ReasonHousehold} {
		switch oapi.DuplicateReason(r) {
		case oapi.DuplicateReasonEmail, oapi.DuplicateReasonPhone, oapi.DuplicateReasonName, oapi.DuplicateReasonHousehold:
		default:
			t.Errorf("reason %s is not in the contract", r)
		}
	}
}

func TestCheckPersonForImport(t *testing.T) {
	c, err := CheckPerson(PersonInput{
		FirstName: " Élise ", Emails: []string{"e@example.test"}, Phones: []PhoneInput{{Number: "613-555-0101"}},
		Language: LanguageFrench, Address: &Address{Line1: "1 Example St", City: "Gatineau", Region: "qc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	first, _ := c.Names()
	if first != "Élise" || c.Emails()[0] != "e@example.test" || c.Phones()[0].Number != "+16135550101" ||
		c.Language() != LanguageFrench || c.City() != "Gatineau" {
		t.Errorf("checked = %+v", c)
	}
	for _, in := range []PersonInput{
		{},
		{FirstName: "Sam", Emails: []string{"nope"}},
		{FirstName: "Sam", Address: &Address{Line1: "1 Example St", City: "Ottawa"}},
	} {
		if _, err := CheckPerson(in); err == nil {
			t.Errorf("CheckPerson(%+v) passed", in)
		}
	}
}

func TestParseFieldText(t *testing.T) {
	choice := FieldDef{Kind: FieldChoice, Options: []string{"Ward 7", "Ward 8"}}
	ok := []struct {
		def  FieldDef
		in   string
		want string
	}{
		{FieldDef{Kind: FieldText}, "  hello ", `"hello"`},
		{FieldDef{Kind: FieldNumber}, "3,5", `3.5`},
		{FieldDef{Kind: FieldNumber}, "42", `42`},
		{FieldDef{Kind: FieldYesNo}, "Oui", `true`},
		{FieldDef{Kind: FieldYesNo}, "no", `false`},
		{FieldDef{Kind: FieldDate}, "1950-02-28", `"1950-02-28"`},
		{choice, "ward 8", `"Ward 8"`},
		{choice, "", ""},
	}
	for _, tt := range ok {
		got, err := ParseFieldText(tt.def, "Column 3", tt.in)
		if err != nil || string(got) != tt.want {
			t.Errorf("ParseFieldText(%s, %q) = %s, %v; want %s", tt.def.Kind, tt.in, got, err, tt.want)
		}
	}
	for _, tt := range []struct {
		def FieldDef
		in  string
	}{{FieldDef{Kind: FieldNumber}, "three"}, {FieldDef{Kind: FieldYesNo}, "maybe"}, {FieldDef{Kind: FieldDate}, "28/02/1950"}, {choice, "Ward 9"}} {
		_, err := ParseFieldText(tt.def, "Column 3", tt.in)
		var invalidErr *InvalidError
		if !errors.As(err, &invalidErr) || invalidErr.Field != "Column 3" || strings.Contains(invalidErr.Message, tt.in) {
			t.Errorf("ParseFieldText(%s, %q) = %v", tt.def.Kind, tt.in, err)
		}
	}
	if ValidConsentCondition(ConsentCondition{Channel: ChannelEmail, Status: OptedIn}) != nil ||
		ValidConsentCondition(ConsentCondition{Channel: "fax", Status: OptedIn}) == nil {
		t.Error("ValidConsentCondition")
	}
}
