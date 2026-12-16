package mailboxes

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var testServer = Server{Host: testHost, Port: PortStartTLS, Username: "pat@example.test", Password: "app-password-1"}

const testMessage = "From: pat@example.test\r\nTo: sam@example.test\r\nSubject: Hello\r\n\r\nHello.\r\n"

func stepOf(t *testing.T, err error) Step {
	t.Helper()
	var se *SendError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want a *SendError", err)
	}
	if strings.Contains(err.Error(), testServer.Password) || strings.Contains(err.Error(), testHost) || strings.Contains(err.Error(), "example.test") {
		t.Errorf("the error's text names the server, an address or the password: %q", err.Error())
	}
	return se.Step
}

func TestSendThroughEachPort(t *testing.T) {
	for _, tc := range []struct {
		name       string
		port       int
		implicit   bool
		mechanisms string
	}{
		{"587 with STARTTLS and PLAIN", PortStartTLS, false, ""},
		{"465 with TLS from the start", PortTLS, true, ""},
		{"LOGIN only, as Microsoft 365 offers", PortStartTLS, false, "LOGIN XOAUTH2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, d := startStandIn(t, tc.implicit, func(s *standIn) { s.mechanisms = tc.mechanisms })
			srv := testServer
			srv.Port = tc.port
			if err := d.Send(t.Context(), srv, "pat@example.test", "sam@example.test", []byte(testMessage)); err != nil {
				t.Fatalf("Send: %v", err)
			}
			got := s.received()
			if len(got) != 1 || got[0].from != "pat@example.test" || got[0].to != "sam@example.test" || !strings.Contains(got[0].data, "Subject: Hello") {
				t.Errorf("the server received %+v", got)
			}
		})
	}
}

func TestSendFailuresAreNamed(t *testing.T) {
	for _, tc := range []struct {
		name      string
		implicit  bool
		configure func(*standIn)
		server    func(*Server)
		dialer    func(*Dialer)
		want      Step
	}{
		{name: "no STARTTLS on 587", configure: func(s *standIn) { s.noStartTLS = true }, want: StepTLS},
		{name: "a certificate nobody trusts", dialer: func(d *Dialer) { d.RootCAs = nil }, want: StepTLS},
		{name: "a certificate nobody trusts, on 465", implicit: true, server: func(s *Server) { s.Port = PortTLS }, dialer: func(d *Dialer) { d.RootCAs = nil }, want: StepTLS},
		{name: "a certificate for another name", server: func(s *Server) { s.Host = "other.example.test" }, want: StepTLS},
		{name: "the wrong password", server: func(s *Server) { s.Password = "not-it" }, want: StepSignIn},
		{name: "signing in refused for now", configure: func(s *standIn) { s.temporaryLogin = true }, want: StepConnection},
		{name: "the sender refused", configure: func(s *standIn) { s.refuseSender = true }, want: StepSender},
		{name: "the recipient refused", configure: func(s *standIn) { s.refuseRcpt = true }, want: StepRecipient},
		{name: "a server that does not answer", configure: func(s *standIn) { s.hang = true }, dialer: func(d *Dialer) { d.Timeout = 300 * time.Millisecond }, want: StepTimeout},
		{name: "a closed port", dialer: func(d *Dialer) { d.address = func(string, int) string { return "127.0.0.1:1" } }, want: StepConnection},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, d := startStandIn(t, tc.implicit, tc.configure)
			srv := testServer
			if tc.server != nil {
				tc.server(&srv)
			}
			if tc.dialer != nil {
				tc.dialer(&d)
			}
			err := d.Send(t.Context(), srv, "pat@example.test", "sam@example.test", []byte(testMessage))
			if got := stepOf(t, err); got != tc.want {
				t.Errorf("step = %q, want %q (%v)", got, tc.want, errors.Unwrap(err))
			}
		})
	}
}

func TestSendOnlyToTheInternet(t *testing.T) {
	ctx := t.Context()
	// The dialer itself refuses a private address, even one a name
	// resolves to: here 127.0.0.1, where the stand-in listens.
	s, d := startStandIn(t, false, nil)
	d.AllowPrivate = false
	if got := stepOf(t, d.Send(ctx, testServer, "pat@example.test", "sam@example.test", []byte(testMessage))); got != StepAddress {
		t.Errorf("dialling 127.0.0.1: step = %q, want %q", got, StepAddress)
	}
	if len(s.received()) != 0 {
		t.Error("the stand-in received a message")
	}
	strict := Dialer{}
	for _, host := range []string{"localhost", "mail.localhost", "smtp.corp.internal", "printer.local", "10.0.0.5", "169.254.169.254", "127.0.0.1", "::1", "100.64.0.1"} {
		srv := testServer
		srv.Host = host
		if got := stepOf(t, strict.Send(ctx, srv, "pat@example.test", "sam@example.test", []byte(testMessage))); got != StepAddress {
			t.Errorf("%s: step = %q, want %q", host, got, StepAddress)
		}
	}
	for _, port := range []int{25, 2525, 443} {
		srv := testServer
		srv.Port = port
		if got := stepOf(t, strict.Send(ctx, srv, "pat@example.test", "sam@example.test", []byte(testMessage))); got != StepConnection {
			t.Errorf("port %d: step = %q, want %q", port, got, StepConnection)
		}
	}
}

func TestSendStopsWithItsContext(t *testing.T) {
	_, d := startStandIn(t, false, func(s *standIn) { s.hang = true })
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if got := stepOf(t, d.Send(ctx, testServer, "pat@example.test", "sam@example.test", []byte(testMessage))); got != StepTimeout {
		t.Errorf("step = %q, want %q", got, StepTimeout)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v after its context ended", took)
	}
}

func TestSealer(t *testing.T) {
	key := make([]byte, KeySize)
	s, err := NewSealer(key)
	if err != nil {
		t.Fatal(err)
	}
	tenant, mailbox, other := mustUUID(t), mustUUID(t), mustUUID(t)
	sealed, err := s.Seal("app-password-1", tenant, mailbox)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "app-password-1") {
		t.Error("the sealed password holds the password")
	}
	if got, err := s.Open(sealed, tenant, mailbox); err != nil || got != "app-password-1" {
		t.Errorf("Open = %q, %v", got, err)
	}
	if _, err := s.Open(sealed, tenant, other); err == nil {
		t.Error("a password opened for another mailbox")
	}
	if _, err := s.Open(sealed, other, mailbox); err == nil {
		t.Error("a password opened for another tenant")
	}
	key2 := make([]byte, KeySize)
	key2[0] = 1
	s2, _ := NewSealer(key2)
	if _, err := s2.Open(sealed, tenant, mailbox); err == nil {
		t.Error("a password opened with another key")
	}
	if s, err := SealerFromBase64(""); s != nil || err != nil {
		t.Errorf("an empty key: %v, %v", s, err)
	}
	if _, err := SealerFromBase64("c2hvcnQ="); err == nil || strings.Contains(err.Error(), "c2hvcnQ") {
		t.Errorf("a short key: %v", err)
	}
}

func TestValid(t *testing.T) {
	good := Connect{Address: " pat@example.test ", DisplayName: " Pat ", Host: " SMTP.Example.Test. ", Port: 587, Username: "pat@example.test", Password: "secret"}
	got, err := valid(good)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "pat@example.test" || got.DisplayName != "Pat" || got.Host != "smtp.example.test" {
		t.Errorf("cleaned = %+v", got)
	}
	for _, tc := range []struct {
		field  string
		change func(*Connect)
	}{
		{"address", func(c *Connect) { c.Address = "" }},
		{"address", func(c *Connect) { c.Address = "Pat <pat@example.test>" }},
		{"address", func(c *Connect) { c.Address = "not an address" }},
		{"display_name", func(c *Connect) { c.DisplayName = "two\nlines" }},
		{"display_name", func(c *Connect) { c.DisplayName = strings.Repeat("a", 101) }},
		{"host", func(c *Connect) { c.Host = "" }},
		{"host", func(c *Connect) { c.Host = "smtp" }},
		{"host", func(c *Connect) { c.Host = "smtp.example.test:587" }},
		{"host", func(c *Connect) { c.Host = "smtp_1.example.test" }},
		{"host", func(c *Connect) { c.Host = "-smtp.example.test" }},
		{"port", func(c *Connect) { c.Port = 25 }},
		{"username", func(c *Connect) { c.Username = " " }},
		{"password", func(c *Connect) { c.Password = "" }},
		{"password", func(c *Connect) { c.Password = "a\r\nb" }},
		{"password", func(c *Connect) { c.Password = strings.Repeat("a", 1001) }},
	} {
		in := good
		tc.change(&in)
		_, err := valid(in)
		var inv *InvalidError
		if !errors.As(err, &inv) || inv.Field != tc.field {
			t.Errorf("%+v: err = %v, want a problem with %s", in, err, tc.field)
		}
	}
}

func mustUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}
