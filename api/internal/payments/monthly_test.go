package payments

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/helcim"
)

func TestFirstRenewal(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation(time.DateTime, s, helcim.Zone)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for paid, want := range map[time.Time]string{
		at("2026-12-16 10:00:00"): "2027-01-16",
		at("2027-01-31 09:00:00"): "2027-02-28",
		at("2028-01-31 09:00:00"): "2028-02-29",
		at("2027-03-31 23:30:00"): "2027-04-30",
		// Helcim's day, not UTC's: 05:00 UTC on 1 March is still 28
		// February in Edmonton.
		time.Date(2027, 3, 1, 5, 0, 0, 0, time.UTC): "2027-03-28",
	} {
		if got := firstRenewal(paid).Format(time.DateOnly); got != want {
			t.Errorf("firstRenewal(%v) = %s, want %s", paid, got, want)
		}
	}
}

func TestSubscriptionKey(t *testing.T) {
	id := uuid.MustParse("01934f6e-7c2a-7b3d-8e4f-5a6b7c8d9e0f")
	if got := subscriptionKey(id); got != "01934f6e7c2a7b3d8e4f5a6b7" || len(got) != 25 {
		t.Errorf("subscriptionKey = %q", got)
	}
}

// fakeRecurring answers as Helcim's Recurring API does, and keeps what it
// was sent.
type fakeRecurring struct {
	mu       sync.Mutex
	requests []fakeRequest
	// planCurrency is the currency of the plans it makes.
	planCurrency string
}

func (f *fakeRecurring) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(data, &body)
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Api-Token"), body})
	currency := f.planCurrency
	f.mu.Unlock()
	if currency == "" {
		currency = "CAD"
	}
	w.Header().Set("Content-Type", "application/json")
	plan := func(id, cur string) string {
		return `{"id":` + id + `,"name":"Writ monthly payments","type":"subscription","status":"active","currency":"` + cur +
			`","billingPeriod":"monthly","billingPeriodIncrements":1,"recurringAmount":0}`
	}
	sub := `{"id":9001,"customerCode":"WRIT-0123456789AB","paymentPlanId":7001,"status":"active","recurringAmount":15,` +
		`"payments":[{"id":1,"amount":15,"status":"approved","dateProcessed":"2027-01-16 03:10:00","paymentNumber":1},` +
		`{"id":2,"amount":15.5,"status":"declined","dateProcessed":"2027-02-16 03:10:00","paymentNumber":2},` +
		`{"id":3,"amount":15,"status":"waiting","dateProcessed":"1970-01-01 00:00:00","paymentNumber":3}]}`
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/payment-plans/7001":
		_, _ = io.WriteString(w, plan("7001", "CAD"))
	case r.Method == http.MethodGet && r.URL.Path == "/payment-plans/7002":
		_, _ = io.WriteString(w, plan("7002", "USD"))
	case r.Method == http.MethodPost && r.URL.Path == "/payment-plans":
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"data":[`+plan("7003", currency)+`]}`)
	case r.Method == http.MethodPost && r.URL.Path == "/subscriptions":
		_, _ = io.WriteString(w, `{"data":[`+sub+`]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/subscriptions/9001":
		_, _ = io.WriteString(w, sub)
	case r.Method == http.MethodGet && r.URL.Path == "/subscriptions" && r.URL.Query().Get("customerCode") == "WRIT-0123456789AB":
		_, _ = io.WriteString(w, `{"data":[`+sub+`]}`)
	case r.Method == http.MethodGet && r.URL.Path == "/subscriptions":
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPatch && r.URL.Path == "/subscriptions":
		_, _ = io.WriteString(w, `{"data":[]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeRecurring) last(t *testing.T) fakeRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("nothing was sent to Helcim")
	}
	return f.requests[len(f.requests)-1]
}

func TestHelcimMonthly(t *testing.T) {
	fake := &fakeRecurring{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	h := NewHelcim(server.URL)
	ctx := t.Context()
	const token = "notARealWorkspaceToken0"

	// A plan Writ made before is used again; one Helcim no longer has, or
	// that is not in Canadian dollars, is made anew.
	if id, err := h.MonthlyPlan(ctx, token, "7001"); err != nil || id != "7001" || fake.last(t).method != http.MethodGet {
		t.Errorf("MonthlyPlan(7001) = %q, %v", id, err)
	}
	for _, old := range []string{"", "7002", "7404"} {
		id, err := h.MonthlyPlan(ctx, token, old)
		req := fake.last(t)
		plans, _ := req.body["paymentPlans"].([]any)
		if err != nil || id != "7003" || req.method != http.MethodPost || len(plans) != 1 {
			t.Fatalf("MonthlyPlan(%q) = %q, %v, %+v", old, id, err, req)
		}
		p := plans[0].(map[string]any)
		if p["name"] != PlanName || p["type"] != "subscription" || p["billingPeriod"] != "monthly" || p["billingPeriodIncrements"] != 1.0 ||
			p["dateBilling"] != "Sign-up" || p["termType"] != "forever" || p["recurringAmount"] != 0.0 || p["paymentMethod"] != "card" ||
			p["taxType"] != "no_tax" {
			t.Errorf("plan made = %+v", p)
		}
	}
	fake.planCurrency = "USD"
	if _, err := h.MonthlyPlan(ctx, token, ""); !errors.Is(err, errPlanUnusable) {
		t.Errorf("a plan in US dollars: err = %v", err)
	}

	// A subscription from a day, on the customer's kept card, with a key.
	start := time.Date(2027, 1, 16, 0, 0, 0, 0, time.UTC)
	sub, err := h.Subscribe(ctx, token, helcim.NewSubscription{PlanID: "7001", CustomerCode: "WRIT-0123456789AB", AmountCents: 1500, Start: start},
		"01934f6e7c2a7b3d8e4f5a6b7")
	if err != nil || sub.ID != "9001" || sub.Ended() {
		t.Fatalf("Subscribe = %+v, %v", sub, err)
	}
	req := fake.last(t)
	subs, _ := req.body["subscriptions"].([]any)
	if len(subs) != 1 {
		t.Fatalf("subscribe = %+v", req)
	}
	if s := subs[0].(map[string]any); s["dateActivated"] != "2027-01-16" || s["paymentPlanId"] != 7001.0 ||
		s["customerCode"] != "WRIT-0123456789AB" || s["recurringAmount"] != 15.0 || s["paymentMethod"] != "card" {
		t.Errorf("subscription sent = %+v", s)
	}

	// Read back with its payments: only the approved one counts.
	got, err := h.Subscription(ctx, token, "9001")
	if err != nil || len(got.Payments) != 3 || !strings.Contains(fake.last(t).query, "includeSubObjects=true") {
		t.Fatalf("Subscription = %+v, %v", got, err)
	}
	first, second, waiting := got.Payments[0], got.Payments[1], got.Payments[2]
	if c, ok := first.Cents(); !first.Approved() || !ok || c != 1500 || first.Number != 1 ||
		!first.Processed.Equal(time.Date(2027, 1, 16, 3, 10, 0, 0, helcim.Zone)) {
		t.Errorf("first = %+v", first)
	}
	if c, ok := second.Cents(); second.Approved() || !ok || c != 1550 {
		t.Errorf("second = %+v", second)
	}
	if waiting.Approved() || !waiting.Processed.IsZero() {
		t.Errorf("waiting = %+v", waiting)
	}
	if _, err := h.Subscription(ctx, token, "404"); !errors.Is(err, errNoSubscription) {
		t.Errorf("unknown subscription: err = %v", err)
	}
	if list, err := h.SubscriptionsOf(ctx, token, "WRIT-0123456789AB"); err != nil || len(list) != 1 || list[0].ID != "9001" {
		t.Errorf("SubscriptionsOf = %+v, %v", list, err)
	}
	if list, err := h.SubscriptionsOf(ctx, token, "WRIT-FFFFFFFFFFFF"); err != nil || len(list) != 0 {
		t.Errorf("SubscriptionsOf a customer with none = %+v, %v", list, err)
	}
	if err := h.CancelSubscription(ctx, token, "9001"); err != nil {
		t.Fatal(err)
	}
	req = fake.last(t)
	subs, _ = req.body["subscriptions"].([]any)
	if req.method != http.MethodPatch || len(subs) != 1 || subs[0].(map[string]any)["status"] != "cancelled" || subs[0].(map[string]any)["id"] != 9001.0 {
		t.Errorf("cancel = %+v", req)
	}
}

func TestHelcimMonthlyPurchase(t *testing.T) {
	fake := &fakeHelcim{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	h := NewHelcim(server.URL)
	const token = "notARealWorkspaceToken0"
	purchase := Purchase{AmountCents: 1500, Description: "Monthly giving", InvoiceNumber: "WRIT-0123456789AB", Language: "en"}

	// Once: a guest, no customer.
	if _, err := h.StartPurchase(t.Context(), token, purchase); err != nil {
		t.Fatal(err)
	}
	if req := fake.last(t); req.body["customerRequest"] != nil || req.body["setAsDefaultPaymentMethod"] != nil {
		t.Errorf("once = %+v", req.body)
	}
	// Monthly: Helcim keeps the card on a new customer, named by the
	// payer or else by its code.
	for name, want := range map[string]string{"Robin Example": "Robin Example", "": "WRIT-0123456789AB"} {
		purchase.CustomerCode, purchase.PayerName = "WRIT-0123456789AB", name
		if _, err := h.StartPurchase(t.Context(), token, purchase); err != nil {
			t.Fatal(err)
		}
		req := fake.last(t)
		customer, _ := req.body["customerRequest"].(map[string]any)
		if customer["customerCode"] != "WRIT-0123456789AB" || customer["contactName"] != want || req.body["setAsDefaultPaymentMethod"] != 1.0 {
			t.Errorf("monthly with %q = %+v", name, req.body)
		}
	}
}

func TestStandInMonthly(t *testing.T) {
	s, err := NewStandIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const token = "notARealWorkspaceToken0"

	// The customer code goes on the purchase's transaction.
	id, err := s.StartPurchase(ctx, token, Purchase{AmountCents: 1500, InvoiceNumber: "WRIT-0123456789AB", CustomerCode: "WRIT-0123456789AB"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Transaction(ctx, token, id); err != nil || got.CustomerCode != "WRIT-0123456789AB" {
		t.Errorf("transaction = %+v, %v", got, err)
	}

	plan, err := s.MonthlyPlan(ctx, token, "")
	if err != nil || plan == "" {
		t.Fatal(plan, err)
	}
	if again, err := s.MonthlyPlan(ctx, token, plan); err != nil || again != plan {
		t.Errorf("the plan again = %q, %v", again, err)
	}
	n := helcim.NewSubscription{PlanID: plan, CustomerCode: "WRIT-0123456789AB", AmountCents: 1500, Start: time.Now().AddDate(0, 1, 0)}
	sub, err := s.Subscribe(ctx, token, n, "key0000000000000000000001")
	if err != nil || sub.Status != "active" || sub.PlanID != plan {
		t.Fatalf("Subscribe = %+v, %v", sub, err)
	}
	if _, err := s.Subscribe(ctx, token, n, "key0000000000000000000001"); !errors.Is(err, ErrProviderUnavailable) {
		t.Errorf("a key used again: err = %v", err)
	}
	if _, err := s.Subscribe(ctx, "a-token-the-stand-in-refused", n, "key0000000000000000000002"); !errors.Is(err, ErrTokenRefused) {
		t.Errorf("a refused token: err = %v", err)
	}
	if err := s.TakeMonth(sub.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.TakeMonth(sub.ID, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.Subscription(ctx, token, sub.ID)
	if err != nil || len(got.Payments) != 2 || !got.Payments[0].Approved() || got.Payments[1].Approved() || got.Payments[1].Number != 2 {
		t.Errorf("after two months = %+v, %v", got, err)
	}
	if list, err := s.SubscriptionsOf(ctx, token, "WRIT-0123456789AB"); err != nil || len(list) != 1 || list[0].ID != sub.ID {
		t.Errorf("SubscriptionsOf = %+v, %v", list, err)
	}
	if err := s.CancelSubscription(ctx, token, sub.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Subscription(ctx, token, sub.ID); !got.Ended() {
		t.Errorf("cancelled = %+v", got)
	}
	if _, err := s.Subscription(ctx, token, "1"); !errors.Is(err, errNoSubscription) {
		t.Errorf("unknown: err = %v", err)
	}
	if err := s.CancelInHelcim("1"); !errors.Is(err, errNoSubscription) {
		t.Errorf("unknown: err = %v", err)
	}
}
