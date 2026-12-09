package payments

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidSignature(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"id":"evt_1"}`)
	good := Sign(body, "whsec_a", now)
	for name, c := range map[string]struct {
		header string
		body   []byte
		want   bool
	}{
		"signed":                   {good, body, true},
		"another body":             {good, []byte(`{"id":"evt_2"}`), false},
		"another secret":           {Sign(body, "whsec_b", now), body, false},
		"six minutes old":          {Sign(body, "whsec_a", now.Add(-6*time.Minute)), body, false},
		"six minutes ahead":        {Sign(body, "whsec_a", now.Add(6*time.Minute)), body, false},
		"four minutes old":         {Sign(body, "whsec_a", now.Add(-4*time.Minute)), body, true},
		"one of two signatures":    {good + ",v1=00ff", body, true},
		"a rolled secret's first":  {strings.Replace(good, "v1=", "v1=00ff,v1=", 1), body, true},
		"only v0":                  {strings.Replace(good, "v1=", "v0=", 1), body, false},
		"no time":                  {good[strings.Index(good, ",")+1:], body, false},
		"empty":                    {"", body, false},
		"not a time":               {"t=soon," + good[strings.Index(good, ",")+1:], body, false},
		"spaces Stripe never adds": {strings.ReplaceAll(good, ",", ", "), body, true},
	} {
		if got := ValidSignature(c.body, c.header, "whsec_a", now); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestCheckInput(t *testing.T) {
	for field, in := range map[string]PaymentInput{
		"amount_cents": {AmountCents: 99, Kind: OneOff, Description: "x"},
		"kind":         {AmountCents: 100, Kind: "weekly", Description: "x"},
		"description":  {AmountCents: 100, Kind: OneOff, Description: strings.Repeat("é", 201)},
		"language":     {AmountCents: 100, Kind: OneOff, Description: "x", Language: "de"},
	} {
		var invalidErr *InvalidError
		if err := checkInput(&in); !errors.As(err, &invalidErr) || invalidErr.Field != field {
			t.Errorf("%s: err = %v", field, err)
		}
	}
	for _, d := range []string{"", "  ", "a\nb"} {
		in := PaymentInput{AmountCents: 100, Kind: OneOff, Description: d}
		if err := checkInput(&in); err == nil {
			t.Errorf("description %q taken", d)
		}
	}
	in := PaymentInput{AmountCents: MaxAmountCents, Kind: Monthly, Description: " Monthly giving "}
	if err := checkInput(&in); err != nil || in.Description != "Monthly giving" || in.Language != "en" {
		t.Errorf("checked = %+v, %v", in, err)
	}
	if in := (PaymentInput{AmountCents: MaxAmountCents + 1, Kind: OneOff, Description: "x"}); checkInput(&in) == nil {
		t.Error("more than $100,000 taken")
	}
}

func TestClip(t *testing.T) {
	long := strings.Repeat("é", 5)
	if got := clip(&long, 3); *got != "ééé" {
		t.Errorf("clip = %q", *got)
	}
	empty := ""
	if clip(&empty, 3) != nil || clip(nil, 3) != nil {
		t.Error("an empty value was kept")
	}
}

// fakeStripe answers as Stripe's API does, and keeps what it was sent.
type fakeStripe struct {
	mu       sync.Mutex
	requests []fakeRequest
	status   int
}

type fakeRequest struct {
	method, path, account, auth string
	form                        url.Values
}

func (f *fakeStripe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(body))
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{r.Method, r.URL.Path, r.Header.Get("Stripe-Account"), r.Header.Get("Authorization"), form})
	status := f.status
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status != 0 {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"No such account: alex@example.test"}}`)
		return
	}
	switch {
	case r.URL.Path == "/v1/accounts":
		_, _ = io.WriteString(w, `{"id":"acct_123","object":"account"}`)
	case r.URL.Path == "/v1/account_links":
		_, _ = io.WriteString(w, `{"object":"account_link","url":"https://connect.stripe.test/setup/abc"}`)
	case strings.HasPrefix(r.URL.Path, "/v1/accounts/"):
		_, _ = io.WriteString(w, `{"id":"acct_123","object":"account","charges_enabled":true,"details_submitted":true}`)
	case r.URL.Path == "/v1/checkout/sessions":
		_, _ = io.WriteString(w, `{"id":"cs_123","object":"checkout.session","url":"https://checkout.stripe.test/c/pay/cs_123"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeStripe) last(t *testing.T) fakeRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("nothing was sent to Stripe")
	}
	return f.requests[len(f.requests)-1]
}

func TestStripe(t *testing.T) {
	fake := &fakeStripe{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	s := NewStripe("sk_test_0000000000", server.URL)
	ctx := t.Context()

	id, err := s.CreateAccount(ctx, "")
	if err != nil || id != "acct_123" {
		t.Fatalf("CreateAccount = %q, %v", id, err)
	}
	req := fake.last(t)
	for key, want := range map[string]string{
		"country": "CA", "controller[stripe_dashboard][type]": "full", "controller[losses][payments]": "stripe", "controller[fees][payer]": "account",
	} {
		if got := req.form.Get(key); got != want {
			t.Errorf("account %s = %q, want %q", key, got, want)
		}
	}
	if req.auth != "Bearer sk_test_0000000000" || req.account != "" {
		t.Errorf("account request auth %q, Stripe-Account %q", req.auth, req.account)
	}

	link, err := s.OnboardingLink(ctx, "acct_123", "https://app.example.test/r", "https://app.example.test/b")
	if err != nil || link != "https://connect.stripe.test/setup/abc" {
		t.Fatalf("OnboardingLink = %q, %v", link, err)
	}
	if req := fake.last(t); req.form.Get("type") != "account_onboarding" || req.form.Get("account") != "acct_123" ||
		req.form.Get("refresh_url") != "https://app.example.test/r" || req.form.Get("return_url") != "https://app.example.test/b" {
		t.Errorf("link form = %v", req.form)
	}

	state, err := s.Account(ctx, "acct_123")
	if err != nil || !state.ChargesEnabled || !state.DetailsSubmitted || fake.last(t).path != "/v1/accounts/acct_123" {
		t.Errorf("Account = %+v, %v", state, err)
	}

	payment := uuid.New()
	expires := time.Unix(1_800_000_000, 0)
	for _, kind := range []Kind{OneOff, Monthly} {
		cs, err := s.CreateCheckout(ctx, "acct_123", Checkout{
			PaymentID: payment, Kind: kind, AmountCents: 2500, Description: "Spring appeal", Email: "alex@example.test", Language: "fr",
			SuccessURL: "https://app.example.test/fr/payments/thanks?session_id={CHECKOUT_SESSION_ID}", CancelURL: "https://app.example.test/fr/payments/cancelled",
			ExpiresAt: expires,
		})
		if err != nil || cs.ID != "cs_123" || cs.URL != "https://checkout.stripe.test/c/pay/cs_123" {
			t.Fatalf("CreateCheckout = %+v, %v", cs, err)
		}
		req := fake.last(t)
		want := map[string]string{
			"mode": "payment", "line_items[0][price_data][currency]": "cad", "line_items[0][price_data][unit_amount]": "2500",
			"line_items[0][price_data][product_data][name]": "Spring appeal", "line_items[0][quantity]": "1",
			"locale": "fr", "customer_email": "alex@example.test", "client_reference_id": payment.String(),
			"metadata[writ_payment_id]": payment.String(), "expires_at": "1800000000",
			"success_url": "https://app.example.test/fr/payments/thanks?session_id={CHECKOUT_SESSION_ID}",
			"line_items[0][price_data][recurring][interval]": "",
		}
		if kind == Monthly {
			want["mode"], want["line_items[0][price_data][recurring][interval]"] = "subscription", "month"
		}
		for key, v := range want {
			if got := req.form.Get(key); got != v {
				t.Errorf("%s checkout %s = %q, want %q", kind, key, got, v)
			}
		}
		if req.account != "acct_123" {
			t.Errorf("%s checkout Stripe-Account = %q, want the connected account (a direct charge)", kind, req.account)
		}
	}

	// Stripe's refusals become ErrProviderUnavailable, without Stripe's
	// message, which can repeat what was sent.
	fake.status = http.StatusBadRequest
	_, err = s.Account(ctx, "acct_123")
	if !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), "alex@example.test") || !strings.Contains(err.Error(), "resource_missing") {
		t.Errorf("err = %v", err)
	}
}

func TestSetup(t *testing.T) {
	if p, err := Setup(Settings{}); p != nil || err != nil {
		t.Errorf("neither = %v, %v", p, err)
	}
	if _, err := Setup(Settings{SecretKey: "sk_test_x", Dir: t.TempDir()}); err == nil {
		t.Error("both were taken")
	}
	if p, err := Setup(Settings{SecretKey: "sk_test_x"}); err != nil || Mode(p) != "stripe" {
		t.Errorf("key = %v, %v", Mode(p), err)
	}
	p, err := Setup(Settings{Dir: t.TempDir()})
	if err != nil || Mode(p) != "stand-in" {
		t.Fatalf("folder = %v, %v", Mode(p), err)
	}
	id, err := p.CreateAccount(t.Context(), "")
	if err != nil || !strings.HasPrefix(id, "acct_standin") {
		t.Fatalf("stand-in account = %q, %v", id, err)
	}
	cs, err := p.CreateCheckout(t.Context(), id, Checkout{SuccessURL: "https://app.example.test/thanks?session_id={CHECKOUT_SESSION_ID}"})
	if err != nil || !strings.HasPrefix(cs.ID, "cs_standin") || cs.URL != "https://app.example.test/thanks?session_id="+cs.ID {
		t.Errorf("stand-in checkout = %+v, %v", cs, err)
	}
}
