package mailin

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// The people and addresses here are fictional.

func crlf(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }

func TestParsePlain(t *testing.T) {
	m, err := Parse(crlf(`From: "Sam Rivera" <Sam.Rivera@Example.ca>
To: riverside-abc@cases.example.ca
Subject: =?UTF-8?Q?Fwd:_Re=C3=A7u_[Case_#12]?=
Message-ID: <a1@example.ca>
Date: Thu, 3 Dec 2026 10:00:00 -0500
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: quoted-printable

Bonjour, la r=C3=A9ponse est arriv=C3=A9e.
`))
	if err != nil {
		t.Fatal(err)
	}
	if m.From != "sam.rivera@example.ca" || m.Subject != "Fwd: Reçu [Case #12]" || m.MessageID != "<a1@example.ca>" {
		t.Fatalf("got %+v", m)
	}
	if m.Text != "Bonjour, la réponse est arrivée." {
		t.Fatalf("text %q", m.Text)
	}
	if m.Date.IsZero() || len(m.Attachments) != 0 {
		t.Fatalf("got %+v", m)
	}
}

func TestParseMultipartWithAttachmentsAndForward(t *testing.T) {
	pdf := []byte("%PDF-1.7\nfictional\n")
	m, err := Parse(crlf(`From: sam.rivera@example.ca
Subject: Fwd: housing
Content-Type: multipart/mixed; boundary="outer"

--outer
Content-Type: multipart/alternative; boundary="alt"

--alt
Content-Type: text/html; charset=windows-1252

<p>See below &amp; attached.<br>Thanks</p><script>x()</script>
--alt--
--outer
Content-Type: application/pdf; name="letter.pdf"
Content-Disposition: attachment; filename="letter.pdf"
Content-Transfer-Encoding: base64

` + base64.StdEncoding.EncodeToString(pdf) + `
--outer
Content-Type: message/rfc822

From: Alex Tremblay <alex@example.org>
Subject: My housing
Content-Type: multipart/mixed; boundary="inner"

--inner
Content-Type: text/plain

I need help with my lease.
--inner
Content-Type: image/png
Content-Disposition: attachment; filename="photo.png"

not really a png
--inner--
--outer--
`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(m.Text, "See below & attached.\nThanks") || strings.Contains(m.Text, "x()") {
		t.Fatalf("text %q", m.Text)
	}
	if !strings.Contains(m.Text, "---------- Forwarded message ----------\nFrom: Alex Tremblay <alex@example.org>\nSubject: My housing\n\nI need help with my lease.") {
		t.Fatalf("forwarded text missing: %q", m.Text)
	}
	if len(m.Attachments) != 2 || m.Attachments[0].Name != "letter.pdf" || !bytes.Equal(m.Attachments[0].Data, pdf) ||
		m.Attachments[1].Name != "photo.png" {
		t.Fatalf("attachments %+v", m.Attachments)
	}
	if !strings.HasPrefix(m.MessageID, "sha256:") {
		t.Fatalf("message id %q", m.MessageID)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, raw := range map[string][]byte{
		"not mail":    []byte("hello"),
		"no sender":   crlf("Subject: x\n\nbody\n"),
		"two senders": crlf("From: a@example.ca, b@example.ca\nSubject: x\n\nbody\n"),
		"no boundary": crlf("From: a@example.ca\nContent-Type: multipart/mixed\n\nbody\n"),
		"too deep":    deep(10),
	} {
		if _, err := Parse(raw); !errors.Is(err, ErrNotAMessage) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	big := append(crlf("From: a@example.ca\n\n"), make([]byte, MaxMessageBytes)...)
	if _, err := Parse(big); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too large: got %v", err)
	}
}

func deep(n int) []byte {
	var b strings.Builder
	b.WriteString("From: a@example.ca\n")
	for i := range n {
		b.WriteString("Content-Type: multipart/mixed; boundary=\"b" + string(rune('a'+i)) + "\"\n\n--b" + string(rune('a'+i)) + "\n")
	}
	b.WriteString("Content-Type: text/plain\n\nhi\n")
	return crlf(b.String())
}

func TestSameMessageSameID(t *testing.T) {
	raw := crlf("From: a@example.ca\nSubject: x\n\nbody\n")
	a, _ := Parse(raw)
	b, _ := Parse(raw)
	if a.MessageID != b.MessageID {
		t.Fatal("the same message without a Message-ID got two ids")
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("réponse", 3); got != "rép" {
		t.Fatalf("got %q", got)
	}
	if got := Truncate("ok", 3); got != "ok" {
		t.Fatalf("got %q", got)
	}
}

func TestVerdicts(t *testing.T) {
	pass := Verdicts{SPF: "PASS", DKIM: "PASS", DMARC: "PASS", Virus: "PASS"}
	if !pass.Trusted() {
		t.Fatal("all passed")
	}
	if !(Verdicts{SPF: "FAIL", DKIM: "PASS", DMARC: "PASS", Virus: "PASS"}).Trusted() {
		t.Error("DMARC passes through DKIM alone")
	}
	for name, v := range map[string]Verdicts{
		// The spoofer's own domain passes SPF; the From is someone else's.
		"SPF for another domain": {SPF: "PASS", DKIM: "GRAY", DMARC: "GRAY", Virus: "PASS"},
		"DMARC failed":           {SPF: "PASS", DKIM: "PASS", DMARC: "FAIL", Virus: "PASS"},
		"virus":                  {SPF: "PASS", DKIM: "PASS", DMARC: "PASS", Virus: "FAIL"},
		"not scanned":            {SPF: "PASS", DKIM: "PASS", DMARC: "PASS", Virus: "PROCESSING_FAILED"},
	} {
		if v.Trusted() {
			t.Errorf("%s: trusted", name)
		}
	}
}
