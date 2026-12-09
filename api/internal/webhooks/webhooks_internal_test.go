package webhooks

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/events"
)

// The example in the Standard Webhooks specification.
func TestSignMatchesTheStandard(t *testing.T) {
	got, err := Sign("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "msg_p5jXN8AQM9LWM0D4loKWxJek", 1614265330, []byte(`{"test": 2432232314}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="; got != want {
		t.Errorf("Sign = %q, want %q", got, want)
	}
	for _, bad := range []string{"", "MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "whsec_not base64!"} {
		if _, err := Sign(bad, "id", 1, nil); err == nil {
			t.Errorf("Sign accepted the secret %q", bad)
		}
	}
	s, err := NewSecret()
	if err != nil || !strings.HasPrefix(s, SecretPrefix) || len(s) != len(SecretPrefix)+44 {
		t.Errorf("NewSecret = %q (%v)", s, err)
	}
}

func TestSealer(t *testing.T) {
	s, err := NewSealer(bytes.Repeat([]byte{3}, KeySize))
	if err != nil {
		t.Fatal(err)
	}
	tenant, endpoint := uuid.New(), uuid.New()
	sealed, err := s.Seal("whsec_example", tenant, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("whsec_example")) {
		t.Error("the sealed secret holds the secret")
	}
	if got, err := s.Open(sealed, tenant, endpoint); err != nil || got != "whsec_example" {
		t.Errorf("Open = %q, %v", got, err)
	}
	if _, err := s.Open(sealed, tenant, uuid.New()); err == nil {
		t.Error("a secret opened for another endpoint")
	}
	if _, err := s.Open(sealed, uuid.New(), endpoint); err == nil {
		t.Error("a secret opened for another tenant")
	}
	other, _ := NewSealer(bytes.Repeat([]byte{4}, KeySize))
	if _, err := other.Open(sealed, tenant, endpoint); err == nil {
		t.Error("a secret opened with another key")
	}
	if s, err := SealerFromBase64(""); s != nil || err != nil {
		t.Errorf("no key = %v, %v", s, err)
	}
	if _, err := SealerFromBase64("c2hvcnQ="); err == nil {
		t.Error("a short key was accepted")
	}
}

func TestValidURL(t *testing.T) {
	for _, ok := range []string{"https://hooks.example.test/in?x=1", " https://example.test:8443/path ", "https://203.0.113.9/hook"} {
		if _, err := ValidURL(ok, false); err != nil {
			t.Errorf("ValidURL(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "http://example.test/hook", "ftp://example.test", "https://", "https://user:pass@example.test/",
		"https://example.test/#frag", "https://localhost/hook", "https://api.localhost/", "https://db.internal/",
		"https://127.0.0.1/", "https://10.0.0.5/", "https://169.254.169.254/latest/meta-data", "https://[::1]/",
		"https://[fd00::1]/", "https://100.64.0.1/", "https://192.168.1.1/", "https://0.0.0.0/",
		"https://example.test/a b", "https://example.test/" + strings.Repeat("a", MaxURLLength),
	} {
		var inv *InvalidError
		if _, err := ValidURL(bad, false); !errors.As(err, &inv) || inv.Field != "url" {
			t.Errorf("ValidURL(%q) = %v", bad, err)
		}
	}
	if _, err := ValidURL("http://127.0.0.1:8080/hook", true); err != nil {
		t.Errorf("local development: %v", err)
	}
}

func TestPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"203.0.113.9": true, "8.8.8.8": true, "2001:4860:4860::8888": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.0.1": false, "169.254.169.254": false,
		"100.64.1.1": false, "0.0.0.0": false, "::1": false, "fe80::1": false, "fd00:ec2::254": false,
		"224.0.0.1": false, "::ffff:127.0.0.1": false, "255.255.255.255": false,
	} {
		if got := Public(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Public(%s) = %v", addr, got)
		}
	}
}

// A name that resolves inside the network is refused when connecting.
func TestDeliveryRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer srv.Close()
	w := &DeliverWorker{}
	secret, _ := NewSecret()
	url := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	_, err := w.send(context.Background(), url, "id", secret, []byte("{}"))
	var f failure
	if !errors.As(err, &f) || f.reason != "address_not_allowed" {
		t.Errorf("sending to localhost = %v", err)
	}
	w.AllowPrivate = true
	if status, err := w.send(context.Background(), url, "id", secret, []byte("{}")); err != nil || status != http.StatusOK {
		t.Errorf("with AllowPrivate = %d, %v", status, err)
	}
}

func TestDeliveryDoesNotFollowRedirects(t *testing.T) {
	var followed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed = true
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	secret, _ := NewSecret()
	_, err := (&DeliverWorker{AllowPrivate: true}).send(context.Background(), srv.URL, "id", secret, []byte("{}"))
	var f failure
	if !errors.As(err, &f) || f.reason != "redirect" || f.status != http.StatusTemporaryRedirect || followed {
		t.Errorf("a redirect = %v (followed %v)", err, followed)
	}
}

func TestValidEvents(t *testing.T) {
	got, err := validEvents([]events.Type{events.CaseClosed, events.PersonCreated, events.CaseClosed})
	if err != nil || !slices.Equal(got, []string{"person.created", "case.closed"}) {
		t.Errorf("validEvents = %v, %v", got, err)
	}
	for _, bad := range [][]events.Type{nil, {}, {"webhook.test"}, {"person.created", "person.exploded"}} {
		if _, err := validEvents(bad); err == nil {
			t.Errorf("validEvents(%v) passed", bad)
		}
	}
}

// The events Writ sends are the spec's WebhookEventType, in order.
func TestEventTypesMatchTheSpec(t *testing.T) {
	spec, err := os.ReadFile("../../../openapi/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)\n    WebhookEventType:\n.*?      enum:\n((?:        - \S+\n)+)`).FindSubmatch(spec)
	if block == nil {
		t.Fatal("WebhookEventType's enum not found in the spec")
	}
	var inSpec []events.Type
	for _, line := range strings.Split(strings.TrimSpace(string(block[1])), "\n") {
		inSpec = append(inSpec, events.Type(strings.TrimPrefix(strings.TrimSpace(line), "- ")))
	}
	if !slices.Equal(inSpec, events.Types) {
		t.Errorf("spec %v, events.Types %v", inSpec, events.Types)
	}
}
