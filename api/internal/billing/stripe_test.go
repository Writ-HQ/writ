package billing

import (
	"context"
	"encoding/json"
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

	"github.com/Writ-HQ/writ/api/internal/stripehook"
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
	case "/v1/prices/price_month":
		_, _ = io.WriteString(w, `{"id":"price_month","object":"price","active":true,"currency":"cad","recurring":{"interval":"month","interval_count":1}}`)
	case "/v1/prices/price_year":
		_, _ = io.WriteString(w, `{"id":"price_year","object":"price","active":true,"currency":"cad","recurring":{"interval":"year","interval_count":1}}`)
	case "/v1/prices/price_usd":
		_, _ = io.WriteString(w, `{"id":"price_usd","object":"price","active":true,"currency":"usd","recurring":{"interval":"month","interval_count":1}}`)
	case "/v1/prices/price_quarter":
		_, _ = io.WriteString(w, `{"id":"price_quarter","object":"price","active":true,"currency":"cad","recurring":{"interval":"month","interval_count":3}}`)
	case "/v1/prices/price_once":
		_, _ = io.WriteString(w, `{"id":"price_once","object":"price","active":true,"currency":"cad","recurring":null}`)
	case "/v1/prices/price_archived":
		_, _ = io.WriteString(w, `{"id":"price_archived","object":"price","active":false,"currency":"cad","recurring":{"interval":"month","interval_count":1}}`)
	case "/v1/prices/price_gone":
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","code":"resource_missing","message":"No such price"}}`)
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

func TestCheckPrices(t *testing.T) {
	server := httptest.NewServer(&fakeStripe{})
	t.Cleanup(server.Close)
	s := NewStripe("rk_test_0000000000", server.URL)
	if err := s.CheckPrices(t.Context(), Prices{Monthly: "price_month", Yearly: "price_year"}); err != nil {
		t.Errorf("good prices: %v", err)
	}
	for name, prices := range map[string]Prices{
		"in US dollars":           {Monthly: "price_usd"},
		"every three months":      {Monthly: "price_quarter"},
		"a monthly price, yearly": {Yearly: "price_month"},
		"a yearly price, monthly": {Monthly: "price_year"},
		"once":                    {Monthly: "price_once"},
		"archived":                {Monthly: "price_archived"},
		"not in Stripe":           {Monthly: "price_gone"},
	} {
		if err := s.CheckPrices(t.Context(), prices); !errors.Is(err, ErrPriceMismatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	down := NewStripe("rk_test_0000000000", "http://127.0.0.1:1")
	if err := down.CheckPrices(t.Context(), Prices{Monthly: "price_month"}); !errors.Is(err, ErrProviderUnavailable) {
		t.Errorf("Stripe down: %v", err)
	}
}

func TestStandInDelivers(t *testing.T) {
	s, err := NewStandIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	var got []stripehook.Event
	s.Secret, s.Now = "whsec_dev", func() time.Time { return now }
	s.Deliver = func(_ context.Context, body []byte, signature string) error {
		e, err := stripehook.Read(body, signature, "whsec_dev", now)
		got = append(got, e)
		return err
	}
	trialEnd := now.Add(5 * 24 * time.Hour)
	for _, end := range []*time.Time{nil, &trialEnd} {
		if _, err := s.CreateCheckout(t.Context(), Checkout{CustomerID: "cus_standin1", PriceID: "price_month", TrialEnd: end}); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d events delivered", len(got))
	}
	for i, want := range []struct {
		status    string
		periodEnd time.Time
	}{{"active", now.AddDate(0, 1, 0)}, {"trialing", trialEnd}} {
		e := got[i]
		var sub subscriptionObject
		if err := json.Unmarshal(e.Data.Object, &sub); err != nil {
			t.Fatal(err)
		}
		if e.Type != "customer.subscription.created" || e.Created != now.Unix() || !subscriptionIDShape.MatchString(sub.ID) ||
			sub.Customer != "cus_standin1" || sub.Status != want.status || len(sub.Items.Data) != 1 ||
			sub.Items.Data[0].Price.ID != "price_month" || sub.Items.Data[0].CurrentPeriodEnd != want.periodEnd.Unix() {
			t.Errorf("event %d: %+v, subscription %+v", i, e, sub)
		}
	}
	if err := s.CheckPrices(t.Context(), Prices{Monthly: "anything"}); err != nil {
		t.Errorf("stand-in CheckPrices: %v", err)
	}
}

func TestSetup(t *testing.T) {
	if p, err := Setup(Settings{}); p != nil || err != nil || Mode(p) != "off" {
		t.Errorf("neither = %v, %v", p, err)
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
