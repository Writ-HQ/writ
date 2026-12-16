package messaging

import (
	"context"
	"errors"
	"testing"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func TestCleanDomain(t *testing.T) {
	for in, want := range map[string]string{
		"Riverside-Office.CA.":    "riverside-office.ca",
		" news.example.ca ":       "news.example.ca",
		"xn--qubec-csa.example":   "xn--qubec-csa.example",
		"a.xn--lgbbat1ad8j":       "a.xn--lgbbat1ad8j",
		"office-2026.example.org": "office-2026.example.org",
	} {
		if got, err := CleanDomain(in); err != nil || got != want {
			t.Errorf("CleanDomain(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{
		"", "localhost", "example", ".example.ca", "example..ca", "-office.ca", "office-.ca", "office.c", "office.123",
		"québec.ca", "office ca.example", "news@example.ca", "a_b.example.ca", "https://example.ca",
	} {
		if got, err := CleanDomain(in); err == nil {
			t.Errorf("CleanDomain(%q) = %q, accepted", in, got)
		}
	}
}

func TestCleanLocalPart(t *testing.T) {
	for in, want := range map[string]string{"News": "news", "info.office": "info.office", "no-reply": "no-reply", "a+b": "a+b", "x": "x"} {
		if got, err := CleanLocalPart(in); err != nil || got != want {
			t.Errorf("CleanLocalPart(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", ".news", "news.", "a..b", "news letters", "news@x", `"news"`, "é"} {
		if got, err := CleanLocalPart(in); err == nil {
			t.Errorf("CleanLocalPart(%q) = %q, accepted", in, got)
		}
	}
}

func TestReservedDomains(t *testing.T) {
	s := (&Service{}).WithReservedDomains("mail.writhq.ca", "WRITHQ.ca.", "")
	for _, d := range []string{"mail.writhq.ca", "writhq.ca", "news.writhq.ca", "x.mail.writhq.ca"} {
		if !s.isReserved(d) {
			t.Errorf("%s is not reserved", d)
		}
	}
	for _, d := range []string{"notwrithq.ca", "writhq.ca.example", "example.ca"} {
		if s.isReserved(d) {
			t.Errorf("%s is reserved", d)
		}
	}
}

func TestDomainRecords(t *testing.T) {
	d := SendingDomain{Domain: "example.ca", LocalPart: "news"}
	if r := d.Records(); len(r) != 0 {
		t.Errorf("while preparing: %+v", r)
	}
	mx := "feedback-smtp.ca-central-1.amazonses.com"
	d.DkimTokens, d.MailFromMX = []string{"a1", "b2", "c3"}, &mx
	r := d.Records()
	if len(r) != 6 || r[0].Name != "a1._domainkey.example.ca" || r[0].Value != "a1.dkim.amazonses.com" || !r[0].Required ||
		r[3].Type != "MX" || r[3].Value != "10 "+mx || r[3].Required || r[5].Name != "_dmarc.example.ca" {
		t.Errorf("records = %+v", r)
	}
	dmarc := "v=DMARC1; p=quarantine"
	d.DMARC = &dmarc
	if r := d.Records(); len(r) != 5 {
		t.Errorf("with DMARC found: %+v", r)
	}
	if d.Address() != "news@example.ca" {
		t.Errorf("address = %q", d.Address())
	}
}

func TestDMARCLookup(t *testing.T) {
	asked := []string{}
	w := &DomainWorkers{LookupTXT: func(_ context.Context, name string) ([]string, error) {
		asked = append(asked, name)
		if name == "_dmarc.example.ca" {
			return []string{"google-site-verification=x", "V=DMARC1; p=reject"}, nil
		}
		return nil, errors.New("no such host")
	}}
	if got := w.dmarc(t.Context(), "news.example.ca"); got == nil || *got != "V=DMARC1; p=reject" {
		t.Errorf("dmarc = %v", got)
	}
	if len(asked) != 2 || asked[0] != "_dmarc.news.example.ca" {
		t.Errorf("asked %q", asked)
	}
	if got := w.dmarc(t.Context(), "other.ca"); got != nil {
		t.Errorf("none found = %q", *got)
	}
}

func TestFromFor(t *testing.T) {
	m := Mailer{From: "no-reply@mail.writ.test"}
	if got := m.fromFor(Settings{}); got != "no-reply@mail.writ.test" {
		t.Errorf("without a domain: %q", got)
	}
	if got := m.fromFor(Settings{SendFrom: "news@example.ca"}); got != "news@example.ca" {
		t.Errorf("with a domain: %q", got)
	}
}

func TestDomainsOnNeedBothSwitches(t *testing.T) {
	for _, c := range []struct{ mail, domains, want bool }{{true, true, true}, {true, false, false}, {false, true, false}} {
		s := (&Service{mailOn: c.mail}).WithSendingDomains(c.domains)
		if s.DomainsOn() != c.want {
			t.Errorf("mail %v, domains %v: %v", c.mail, c.domains, s.DomainsOn())
		}
		if c.want {
			continue
		}
		if _, err := s.AddSendingDomain(t.Context(), auth.User{}, tenants.Membership{Role: tenants.RoleOwner}, "example.ca", "news"); !errors.Is(err, ErrMailOff) {
			t.Errorf("mail %v, domains %v: adding gave %v", c.mail, c.domains, err)
		}
	}
}
