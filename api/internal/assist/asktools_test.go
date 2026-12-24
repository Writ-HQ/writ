package assist

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/assist/assistdb"
	"github.com/Writ-HQ/writ/api/internal/contacts"
)

func newAskRun() *askRun {
	return &askRun{known: map[string]AskRecord{}, refOf: map[uuid.UUID]string{}, isShown: map[string]bool{}, numbers: map[string]bool{}}
}

// An answer names only records a tool returned, and uses only numbers
// Writ or the member gave (decision 0102).
func TestAskCheck(t *testing.T) {
	for name, tc := range map[string]struct{ in, want, fix string }{
		"refs and totals":        {in: "3 cases wait. [person:1] is on [case:12].", want: "3 cases wait. [person:1] is on [case:12]."},
		"bare refs":              {in: "See case:12 and person:1.", want: "See [case:12] and [person:1]."},
		"refs in one bracket":    {in: "See [case:12, person:1].", want: "See [case:12], [person:1]."},
		"markdown goes":          {in: "## Result\n**3** cases", want: "Result\n3 cases"},
		"thinking goes":          {in: "<thinking>99 things</thinking>3 cases", want: "3 cases"},
		"a numbered list":        {in: "1. [case:12]\n2. [person:1]", want: "1. [case:12]\n2. [person:1]"},
		"a day without its zero": {in: "Opened 5 November 2026.", want: "Opened 5 November 2026."},
		"thousands, English":     {in: "1,234 people", want: "1,234 people"},
		"thousands, French":      {in: "1\u202f234 personnes", want: "1\u202f234 personnes"},
		"a phone in pieces":      {in: "Call 613-555-0123.", want: "Call 613-555-0123."},
		"an invented record":     {in: "See [case:99].", fix: "case:99"},
		"an invented number":     {in: "There are 47 cases.", fix: "47"},
		"an invented thousand":   {in: "There are 1,235 people.", fix: "1,235"},
		"nothing":                {in: " ** ", fix: "empty"},
		"too long":               {in: strings.Repeat("a", maxAnswer+1), fix: "too long"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAskRun()
			r.record("person", uuid.New(), 0, "Alex Example")
			r.record("case", uuid.New(), 12, "Passport")
			r.sawNumbers(`{"total":3,"opened_on":"2026-11-05","people":1234,"phones":["+16135550123"]}`)
			got, err := r.check(tc.in)
			var fix *ToolError
			switch {
			case tc.fix == "" && (err != nil || got != tc.want):
				t.Errorf("got %q, %v; want %q", got, err, tc.want)
			case tc.fix != "" && (!errors.As(err, &fix) || !strings.Contains(fix.Message, tc.fix)):
				t.Errorf("err = %v, want one naming %q", err, tc.fix)
			}
		})
	}
}

// A record keeps its ref; a record of an earlier answer is kept with the
// new one only if it is named again.
func TestAskRecords(t *testing.T) {
	r := newAskRun()
	old, id := uuid.New(), uuid.New()
	r.known["person:1"], r.refOf[old] = AskRecord{Ref: "person:1", Kind: "person", ID: old, Label: "Sam"}, "person:1"
	if a, b := r.record("person", id, 0, "Alex"), r.record("person", id, 0, "Alex"); a != "person:2" || b != a || len(r.shown) != 1 {
		t.Errorf("refs %s and %s, shown %v", a, b, r.shown)
	}
	if _, err := r.check("[person:1] and [person:2]"); err != nil || len(r.shown) != 2 {
		t.Errorf("shown = %v (%v), want both", r.shown, err)
	}
	if _, err := r.resolve("case", "person:1"); err == nil {
		t.Error("a person passed as a case")
	}
	if got, err := r.resolve("person", "[person:1]"); err != nil || got.ID != old {
		t.Errorf("resolve = %v, %v", got, err)
	}
}

func TestAskPick(t *testing.T) {
	names := []string{"Passport", "Pension", "Tax credit"}
	same := func(s string) string { return s }
	for in, want := range map[string]string{"passport": "Passport", " tax ": "Tax credit", "p": "", "visa": ""} {
		got, err := pick("case topic", in, names, same)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("pick(%q) = %q, %v", in, got, err)
		}
		if want == "" && !strings.Contains(err.Error(), "Pension") {
			t.Errorf("%q: %v does not list the topics", in, err)
		}
	}
	if _, err := pick("tag", "x", nil, same); err == nil || !strings.Contains(err.Error(), "none at all") {
		t.Errorf("err = %v", err)
	}
}

func TestAskFieldValue(t *testing.T) {
	for _, tc := range []struct {
		kind     contacts.FieldKind
		in, want string
	}{
		{contacts.FieldYesNo, "Oui", "true"}, {contacts.FieldYesNo, "no", "false"}, {contacts.FieldYesNo, "maybe", ""},
		{contacts.FieldNumber, "12", "12"}, {contacts.FieldNumber, "a dozen", ""}, {contacts.FieldText, "Ward 3", `"Ward 3"`},
	} {
		got, err := askFieldValue(tc.kind, tc.in)
		if string(got) != tc.want || (tc.want == "") != (err != nil) {
			t.Errorf("%s %q = %s, %v", tc.kind, tc.in, got, err)
		}
	}
}

// Blanks a model sends for filters it leaves out are no filter.
func TestAskPeopleEmpty(t *testing.T) {
	if !(askPeople{Tags: []string{""}, RidingLevel: "federal"}).empty() {
		t.Error("blanks count as a filter")
	}
	no := false
	for _, p := range []askPeople{{City: "Ottawa"}, {Tags: []string{"Seniors"}}, {HasEmail: &no}} {
		if p.empty() {
			t.Errorf("%+v is empty", p)
		}
	}
}

// A question whose job died reads as failed, and only the records an
// answer names are returned.
func TestAskMessage(t *testing.T) {
	now := time.Now()
	row := assistdb.AskMessage{Status: AskPending, CreatedAt: now.Add(-askGivenUp - time.Second), Steps: []byte("[]"), Records: []byte("[]")}
	if got, err := askMessage(row, now); err != nil || got.Status != OutcomeFailed {
		t.Errorf("status = %q, %v", got.Status, err)
	}
	row = assistdb.AskMessage{Status: AskAnswered, Answer: "See [case:2].", CreatedAt: now, Steps: []byte("[]"),
		Records: []byte(`[{"ref":"case:1","kind":"case","label":"a"},{"ref":"case:2","kind":"case","label":"b"}]`)}
	if got, err := askMessage(row, now); err != nil || len(got.Records) != 1 || got.Records[0].Label != "b" {
		t.Errorf("records = %v, %v", got.Records, err)
	}
}
