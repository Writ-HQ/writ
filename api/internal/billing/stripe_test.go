package billing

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

// fakeStripe answers the requests the billing provider makes, and keeps
// them.
type fakeStripe struct {
	mu       sync.Mutex
	requests []fakeRequest
	status   int
}

type fakeRequest struct {
	path, account, auth string
	form                url.Values
}

func (f *fakeStripe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(body))
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{r.URL.Path, r.Header.Get("Stripe-Account"), r.Header.Get("Authorization"), form})
	status := f.status
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status != 0 {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"No such customer: owner@example.test"}}`)
		return
	}
	switch r.URL.Path {
	case "/v1/customers":
		_, _ = io.WriteString(w, `{"id":"cus_123","object":"customer"}`)
	case "/v1/checkout/sessions":
		_, _ = io.WriteString(w, `{"id":"cs_123","object":"checkout.session","url":"https://checkout.stripe.test/c/pay/cs_123"}`)
	case "/v1/billing_portal/sessions":
		_, _ = io.WriteString(w, `{"id":"bps_123","object":"billing_portal.session","url":"https://billing.stripe.test/p/session/abc"}`)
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

func requireForm(t *testing.T, what string, req fakeRequest, want map[string]string) {
	t.Helper()
	for key, v := range want {
		if got := req.form.Get(key); got != v {
			t.Errorf("%s %s = %q, want %q", what, key, got, v)
		}
	}
	if req.auth != "Bearer rk_test_0000000000" || req.account != "" {
		t.Errorf("%s: auth %q, Stripe-Account %q: want Writ's own account", what, req.auth, req.account)
	}
}

func TestStripe(t *testing.T) {
	fake := &fakeStripe{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	s := NewStripe("rk_test_0000000000", server.URL)
	ctx := t.Context()
	tenant := uuid.New()

	id, err := s.CreateCustomer(ctx, Customer{TenantID: tenant, Name: "Example Riding Association", Email: "owner@example.test", Language: "fr"})
	if err != nil || id != "cus_123" {
		t.Fatalf("CreateCustomer = %q, %v", id, err)
	}
	requireForm(t, "customer", fake.last(t), map[string]string{
		"name": "Example Riding Association", "email": "owner@example.test", "preferred_locales[0]": "fr-CA",
		"metadata[writ_tenant_id]": tenant.String(),
	})

	trialEnd := time.Unix(1_800_000_000, 0)
	for _, end := range []*time.Time{nil, &trialEnd} {
		link, err := s.CreateCheckout(ctx, Checkout{
			TenantID: tenant, CustomerID: "cus_123", PriceID: "price_m1", Language: "en", TrialEnd: end,
			SuccessURL: "https://app.example.test/en/app/settings/billing?stripe=done",
			CancelURL:  "https://app.example.test/en/app/settings/billing?stripe=cancelled",
		})
		if err != nil || link != "https://checkout.stripe.test/c/pay/cs_123" {
			t.Fatalf("CreateCheckout = %q, %v", link, err)
		}
		want := map[string]string{
			"mode": "subscription", "customer": "cus_123", "line_items[0][price]": "price_m1", "line_items[0][quantity]": "1",
			"automatic_tax[enabled]": "true", "billing_address_collection": "required",
			"customer_update[address]": "auto", "customer_update[name]": "auto", "tax_id_collection[enabled]": "true",
			"subscription_data[metadata][writ_tenant_id]": tenant.String(), "client_reference_id": tenant.String(),
			"locale": "en", "success_url": "https://app.example.test/en/app/settings/billing?stripe=done",
			"subscription_data[trial_end]": "",
		}
		if end != nil {
			want["subscription_data[trial_end]"] = "1800000000"
		}
		requireForm(t, "checkout", fake.last(t), want)
	}

	link, err := s.PortalLink(ctx, "cus_123", "https://app.example.test/fr/app/settings/billing?stripe=portal", "fr")
	if err != nil || link != "https://billing.stripe.test/p/session/abc" {
		t.Fatalf("PortalLink = %q, %v", link, err)
	}
	requireForm(t, "portal", fake.last(t), map[string]string{
		"customer": "cus_123", "return_url": "https://app.example.test/fr/app/settings/billing?stripe=portal", "locale": "fr-CA",
	})

	// Stripe's refusals become ErrProviderUnavailable, without Stripe's
	// message, which can repeat what was sent.
	fake.mu.Lock()
	fake.status = http.StatusBadRequest
	fake.mu.Unlock()
	_, err = s.PortalLink(ctx, "cus_123", "https://app.example.test", "en")
	if !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), "owner@example.test") || !strings.Contains(err.Error(), "resource_missing") {
		t.Errorf("err = %v", err)
	}
}

func TestSetup(t *testing.T) {
	if p, err := Setup(Settings{}); p != nil || err != nil || Mode(p) != "off" {
		t.Errorf("neither = %v, %v", p, err)
	}
	if _, err := Setup(Settings{Key: "rk_test_x", Dir: t.TempDir()}); err == nil {
		t.Error("both were taken")
	}
	if p, err := Setup(Settings{Key: "rk_test_x"}); err != nil || Mode(p) != "stripe" {
		t.Errorf("key = %v, %v", Mode(p), err)
	}
	p, err := Setup(Settings{Dir: t.TempDir()})
	if err != nil || Mode(p) != "stand-in" {
		t.Fatalf("folder = %v, %v", Mode(p), err)
	}
	id, err := p.CreateCustomer(t.Context(), Customer{TenantID: uuid.New(), Name: "Example"})
	if err != nil || !strings.HasPrefix(id, "cus_standin") {
		t.Fatalf("stand-in customer = %q, %v", id, err)
	}
	link, err := p.CreateCheckout(t.Context(), Checkout{CustomerID: id, SuccessURL: "https://app.example.test/done"})
	if err != nil || link != "https://app.example.test/done" {
		t.Errorf("stand-in checkout = %q, %v", link, err)
	}
	if link, err := p.PortalLink(t.Context(), id, "https://app.example.test/back", "en"); err != nil || link != "https://app.example.test/back" {
		t.Errorf("stand-in portal = %q, %v", link, err)
	}
}
