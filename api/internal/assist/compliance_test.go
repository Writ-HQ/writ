package assist

import (
	"errors"
	"strings"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/messaging"
)

func checks(fs []Finding) string {
	var out []string
	for _, f := range fs {
		s := f.Check + ":" + f.Severity
		if f.Language != nil {
			s += ":" + *f.Language
		}
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

func TestRuleFindings(t *testing.T) {
	en := &messaging.Content{Subject: "Hello", Body: "Hi"}
	fr := &messaging.Content{Subject: "Bonjour", Body: "Salut"}
	picture := &messaging.Picture{}
	for _, tt := range []struct {
		name string
		m    messaging.Mailing
		want string
	}{
		{"both languages, opted in", messaging.Mailing{EN: en, FR: fr, RequireOptIn: true}, ""},
		{"English only", messaging.Mailing{EN: en, RequireOptIn: true}, "one_language:note:fr"},
		{"French only, without opt-in", messaging.Mailing{FR: fr}, "one_language:note:en,opt_in:note"},
		{"a picture described in English only", messaging.Mailing{EN: en, FR: fr, RequireOptIn: true, Picture: picture, PictureAlt: map[string]string{"en": "A park", "fr": " "}}, "picture_alt:warning:fr"},
		{"a description for a language not written does not count", messaging.Mailing{EN: en, RequireOptIn: true, Picture: picture, PictureAlt: map[string]string{"fr": "Un parc"}}, "one_language:note:fr,picture_alt:warning:en"},
	} {
		if got := checks(ruleFindings(tt.m)); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestParseFindings(t *testing.T) {
	m := messaging.Mailing{EN: &messaging.Content{Subject: "Town hall", Body: "Join us\non Monday."}}
	// One language only: no language_match; a campaign: no partisan.
	found, summary, err := parseFindings(`{"summary":"Fine.","findings":[
		{"check":"language_match","severity":"warning","excerpt":"x","explanation":"Mismatch."},
		{"check":"partisan","severity":"warning","excerpt":"x","explanation":"Votes."},
		{"check":"plain_language","severity":"warning","language":"de","excerpt":"Join us on Monday.","explanation":"Short."},
		{"check":"plain_language","severity":"note","excerpt":"","explanation":""}]}`, m, false)
	if err != nil || summary != "Fine." || checks(found) != "plain_language:note" || found[0].Excerpt != "Join us on Monday." {
		t.Errorf("found %+v, summary %q, err %v", found, summary, err)
	}
	for _, text := range []string{"", "No JSON here", `{"findings": "many"}`} {
		if _, _, err := parseFindings(text, m, true); !errors.Is(err, errUnreadable) {
			t.Errorf("%q: err = %v", text, err)
		}
	}
	long := `{"summary":"` + strings.Repeat("é", 1000) + `","findings":[]}`
	if _, summary, _ := parseFindings(long, m, true); len([]rune(summary)) != maxSummary {
		t.Errorf("summary of %d characters", len([]rune(summary)))
	}
}
