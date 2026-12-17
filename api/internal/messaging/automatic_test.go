package messaging

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPersonalise(t *testing.T) {
	versions := map[string]Content{
		"en": {Subject: "Welcome {first_name}", Body: "Hello {first_name},\n\nThanks."},
		"fr": {Subject: "Bienvenue", Body: "Bonjour {first_name},"},
	}
	got := personalise(versions, " Léa ", nil)
	if got["en"].Subject != "Welcome Léa" || got["en"].Body != "Hello Léa,\n\nThanks." || got["fr"].Body != "Bonjour Léa," {
		t.Errorf("with a name: %+v", got)
	}
	got = personalise(versions, "", nil)
	if got["en"].Subject != "Welcome" || got["en"].Body != "Hello,\n\nThanks." || got["fr"].Body != "Bonjour," {
		t.Errorf("without a name: %+v", got)
	}
	if versions["en"].Subject != "Welcome {first_name}" {
		t.Error("personalise changed the switch's own text")
	}
}

func TestPersonaliseMembership(t *testing.T) {
	versions := map[string]Content{
		"en": {Subject: "Your {membership} membership", Body: "It ends on {end_date}."},
		"fr": {Subject: "Votre adhésion {membership}", Body: "Elle prend fin le {end_date}."},
	}
	fields := membershipFields(MembershipReminder{NameEN: "Gold", NameFR: "Or", EndsOn: time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)})
	got := personalise(versions, "Léa", fields)
	if got["en"].Subject != "Your Gold membership" || got["en"].Body != "It ends on March 1, 2027." {
		t.Errorf("en: %+v", got["en"])
	}
	if got["fr"].Subject != "Votre adhésion Or" || got["fr"].Body != "Elle prend fin le 1er mars 2027." {
		t.Errorf("fr: %+v", got["fr"])
	}
}

func TestValidAutomatic(t *testing.T) {
	field := uuid.New()
	text := func() *Content { return &Content{Subject: " Hello ", Body: " Hi \r\n"} }
	for name, c := range map[string]struct {
		kind  AutomaticKind
		in    AutomaticInput
		field string
	}{
		"welcome on with no text":     {AutomaticWelcome, AutomaticInput{Enabled: true}, "en"},
		"welcome with a field":        {AutomaticWelcome, AutomaticInput{EN: text(), BirthdayFieldID: &field}, "birthday_field_id"},
		"birthday on with no field":   {AutomaticBirthday, AutomaticInput{Enabled: true, EN: text()}, "birthday_field_id"},
		"case reminder with text":     {AutomaticCaseQuiet, AutomaticInput{Enabled: true, FR: text()}, "en"},
		"case reminder with a field":  {AutomaticCaseQuiet, AutomaticInput{BirthdayFieldID: &field}, "birthday_field_id"},
		"a subject on two lines":      {AutomaticWelcome, AutomaticInput{EN: &Content{Subject: "a\nb", Body: "x"}}, "en.subject"},
		"an empty body":               {AutomaticWelcome, AutomaticInput{FR: &Content{Subject: "a", Body: "  "}}, "fr.body"},
		"a body of 20,001 characters": {AutomaticWelcome, AutomaticInput{EN: &Content{Subject: "a", Body: strings.Repeat("é", 20001)}}, "en.body"},
		"a subject of 201 characters": {AutomaticBirthday, AutomaticInput{EN: &Content{Subject: strings.Repeat("a", 201), Body: "x"}}, "en.subject"},
	} {
		var invalidErr *InvalidError
		if err := validAutomatic(c.kind, &c.in); !errors.As(err, &invalidErr) || invalidErr.Field != c.field {
			t.Errorf("%s: err = %v, want a problem with %s", name, err, c.field)
		}
	}
	for name, c := range map[string]struct {
		kind AutomaticKind
		in   AutomaticInput
	}{
		"welcome off with no text":   {AutomaticWelcome, AutomaticInput{}},
		"welcome on in French":       {AutomaticWelcome, AutomaticInput{Enabled: true, FR: text()}},
		"birthday on with its field": {AutomaticBirthday, AutomaticInput{Enabled: true, EN: text(), BirthdayFieldID: &field}},
		"case reminder on":           {AutomaticCaseQuiet, AutomaticInput{Enabled: true}},
	} {
		if err := validAutomatic(c.kind, &c.in); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	in := AutomaticInput{EN: text()}
	if err := validAutomatic(AutomaticWelcome, &in); err != nil || in.EN.Subject != "Hello" || in.EN.Body != "Hi" {
		t.Errorf("trimmed = %+v, %v", in.EN, err)
	}
}

func TestCaseReminder(t *testing.T) {
	m := Mailer{From: "mail@example.test", WebURL: "https://app.example.test"}
	tenant, caseID, sendID := uuid.New(), uuid.New(), uuid.New()
	e := m.caseReminder(tenant, "Example Office", "en", "staff@example.test", 12, caseID, sendID)
	if e.To != "staff@example.test" || e.FromName != "Writ" || e.Unsubscribe != "" ||
		e.Subject != "Case #12 has been quiet for 14 days" {
		t.Errorf("reminder = %+v", e)
	}
	saysOnly(t, e, []string{
		"https://app.example.test/en/app/casework/" + caseID.String(), "Sent by Writ for Example Office.",
	}, []string{"/fr/", "Envoyé par Writ"})
	fr := m.caseReminder(tenant, "Example Office", "fr", "staff@example.test", 12, caseID, sendID)
	if fr.Subject != "Le dossier no 12 est inactif depuis 14 jours" || !strings.Contains(fr.HTML, `lang="fr"`) {
		t.Errorf("subject = %q", fr.Subject)
	}
	saysOnly(t, fr, []string{
		"https://app.example.test/fr/app/casework/" + caseID.String(), "Envoyé par Writ pour Example Office.",
	}, []string{"/en/", "Sent by Writ"})
	if e.Tags["recipient"] != sendID.String() || e.Tags["automatic"] != "case_quiet" || e.Tags["tenant"] != tenant.String() {
		t.Errorf("tags = %v", e.Tags)
	}
}

func TestAutomaticKinds(t *testing.T) {
	for _, k := range AutomaticKinds {
		if !k.valid() {
			t.Errorf("%s is not valid", k)
		}
	}
	if AutomaticKind("anniversary").valid() {
		t.Error("an unknown switch is valid")
	}
}

// saysOnly fails unless the email's text and HTML say every one of says
// and none of never: an email in one language holds nothing of the other.
func saysOnly(t *testing.T, e Email, says, never []string) {
	t.Helper()
	for _, w := range says {
		if !strings.Contains(e.Text, w) || !strings.Contains(e.HTML, w) {
			t.Errorf("the email does not say %q", w)
		}
	}
	for _, w := range never {
		if strings.Contains(e.Text, w) || strings.Contains(e.HTML, w) || strings.Contains(e.Subject, w) {
			t.Errorf("the email says %q", w)
		}
	}
}
