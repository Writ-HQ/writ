package billing

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeHelcim answers the requests the provider makes, in the shapes
// Helcim's documentation gives, and keeps them.
type fakeHelcim struct {
	mu       sync.Mutex
	requests []fakeRequest
	// subscriptions is how many the list holds, for paging.
	subscriptions int
	status        int
}

type fakeRequest struct {
	method, path, query, token, key string
	body                            map[string]any
}

func (f *fakeHelcim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(data, &body)
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("api-token"), r.Header.Get("idempotency-key"), body})
	status, count := f.status, f.subscriptions
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status != 0 {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"status":"error","errors":{"ERR_VALIDATION_FAILED":[{"code":"ERR_VALIDATION_FAILED","message":"owner@example.test is wrong","source":"Name"}]}}`)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /customers":
		_, _ = io.WriteString(w, `{"id":24332090,"customerCode":"CST1049","businessName":"Example Riding Association"}`)
	case "POST /helcim-pay/initialize":
		_, _ = io.WriteString(w, `{"checkoutToken":"49702e8e38d5db9226b54f","secretToken":"1d4b6437a8aabfe4b0ed93"}`)
	case "GET /card-transactions/17701631":
		_, _ = io.WriteString(w, `{"transactionId":17701631,"dateCreated":"2027-01-05 12:30:45","status":"APPROVED","type":"verify",
			"amount":0,"currency":"CAD","cardType":"VI","cardNumber":"4124939990","customerCode":"CST1049"}`)
	case "GET /payment-plans/1001":
		_, _ = io.WriteString(w, `{"id":1001,"type":"subscription","status":"active","currency":"CAD","billingPeriod":"monthly",
			"billingPeriodIncrements":1,"paymentMethod":"card","recurringAmount":29.99}`)
	case "GET /payment-plans/1002":
		_, _ = io.WriteString(w, `{"id":1002,"type":"subscription","status":"active","currency":"CAD","billingPeriod":"yearly",
			"billingPeriodIncrements":1,"paymentMethod":"card_bank","recurringAmount":299}`)
	case "GET /payment-plans/1003":
		_, _ = io.WriteString(w, `{"id":1003,"type":"cycle","status":"active","currency":"CAD","billingPeriod":"monthly","paymentMethod":"card","recurringAmount":5}`)
	case "GET /payment-plans/1004":
		_, _ = io.WriteString(w, `{"id":1004,"type":"subscription","status":"active","currency":"USD","billingPeriod":"monthly","paymentMethod":"card","recurringAmount":5}`)
	case "GET /payment-plans/1005":
		_, _ = io.WriteString(w, `{"id":1005,"type":"subscription","status":"active","currency":"CAD","billingPeriod":"monthly",
			"billingPeriodIncrements":3,"paymentMethod":"card","recurringAmount":5}`)
	case "GET /payment-plans/1006":
		_, _ = io.WriteString(w, `{"id":1006,"type":"subscription","status":"inactive","currency":"CAD","billingPeriod":"monthly","paymentMethod":"card","recurringAmount":5}`)
	case "GET /payment-plans/1007":
		_, _ = io.WriteString(w, `{"id":1007,"type":"subscription","status":"active","currency":"CAD","billingPeriod":"monthly","paymentMethod":"bank","recurringAmount":5}`)
	case "POST /subscriptions":
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"data":[{"id":5551,"dateActivated":"2027-01-10","dateBilling":"2027-02-10","status":"active",
			"paymentPlanId":1001,"customerCode":"CST1049","hasFailedPayments":"false",
			"payments":[{"id":1,"status":"declined","paymentNumber":1},{"id":2,"status":"waiting","paymentNumber":2}]}]}`)
	case "PATCH /subscriptions", "POST /procedures/process-payment":
		_, _ = io.WriteString(w, `{"data":[]}`)
	case "GET /subscriptions":
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if offset >= count {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var items []string
		for i := offset; i < count && i < offset+pageSize; i++ {
			items = append(items, fmt.Sprintf(`{"id":%d,"customerCode":"CST%d","paymentPlanId":1001,"status":"active","dateBilling":"2027-02-10","hasFailedPayments":"no"}`, 6000+i, i))
		}
		_, _ = io.WriteString(w, "["+strings.Join(items, ",")+"]")
	case "GET /subscriptions/5551":
		_, _ = io.WriteString(w, `[{"id":5551,"status":"active","hasFailedPayments":"true",
			"payments":[{"status":"approved","paymentNumber":1},{"status":"failed","paymentNumber":2},{"status":"waiting","paymentNumber":3}]}]`)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"status":"error","errors":{"ERR_NOT_FOUND":{"code":"ERR_NOT_FOUND","message":"No resource(s) found."}}}`)
	}
}

func (f *fakeHelcim) last(t *testing.T) fakeRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("nothing was sent to Helcim")
	}
	r := f.requests[len(f.requests)-1]
	if r.token != "notARealHelcimToken0000" {
		t.Errorf("%s %s: api-token %q", r.method, r.path, r.token)
	}
	return r
}

func newFake(t *testing.T) (*fakeHelcim, *Helcim) {
	t.Helper()
	fake := &fakeHelcim{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, NewHelcim("notARealHelcimToken0000", server.URL)
}

func TestHelcim(t *testing.T) {
	fake, h := newFake(t)
	ctx := t.Context()

	code, err := h.CreateCustomer(ctx, Customer{TenantID: uuid.New(), Name: "Example Riding Association"})
	if err != nil || code != "CST1049" {
		t.Fatalf("CreateCustomer = %q, %v", code, err)
	}
	if r := fake.last(t); len(r.body) != 1 || r.body["businessName"] != "Example Riding Association" {
		t.Errorf("customer sent %v: want the workspace's name only", r.body)
	}

	token, err := h.StartCheck(ctx, "CST1049", "fr")
	if err != nil || token != "49702e8e38d5db9226b54f" { //nolint:gosec // the fake's checkout token
		t.Fatalf("StartCheck = %q, %v", token, err)
	}
	r := fake.last(t)
	for k, v := range map[string]any{"paymentType": "verify", "amount": 0.0, "currency": "CAD", "customerCode": "CST1049",
		"setAsDefaultPaymentMethod": 1.0, "language": "fr"} {
		if r.body[k] != v {
			t.Errorf("initialize %s = %v, want %v", k, r.body[k], v)
		}
	}

	tr, err := h.Transaction(ctx, "17701631")
	if err != nil || tr.ID != "17701631" || !tr.approvedCheck() || tr.CustomerCode != "CST1049" || !tr.Created.Equal(at("2027-01-05 12:30:45")) {
		t.Errorf("Transaction = %+v, %v", tr, err)
	}
	if _, err := h.Transaction(ctx, "999"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown transaction: %v", err)
	}
	if _, err := h.Transaction(ctx, "../customers"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a transaction id that is not Helcim's: %v", err)
	}

	start := at("2027-01-10 00:00:00")
	sub, err := h.Subscribe(ctx, NewSubscription{PlanID: "1001", CustomerCode: "CST1049", Start: start, Amount: "29.99"}, "0193f1b27c4d7e8f9a0b1c2d3")
	if err != nil || sub.ID != "5551" || sub.PlanID != "1001" || sub.NextBilling == nil || !sub.FailedPayments {
		t.Fatalf("Subscribe = %+v, %v (a declined first charge is a failed payment)", sub, err)
	}
	r = fake.last(t)
	item := r.body["subscriptions"].([]any)[0].(map[string]any)
	if r.key != "0193f1b27c4d7e8f9a0b1c2d3" || item["dateActivated"] != "2027-01-10" || item["paymentPlanId"] != 1001.0 ||
		item["recurringAmount"] != 29.99 || item["paymentMethod"] != "card" || item["customerCode"] != "CST1049" {
		t.Errorf("subscription sent %v with key %q", item, r.key)
	}

	if err := h.Cancel(ctx, "5551"); err != nil {
		t.Fatal(err)
	}
	if r := fake.last(t); r.method != http.MethodPatch || r.body["subscriptions"].([]any)[0].(map[string]any)["status"] != "cancelled" {
		t.Errorf("cancel sent %+v", r)
	}

	p, ok, err := h.LatestPayment(ctx, "5551")
	if err != nil || !ok || p.Number != 2 || !p.failed() {
		t.Errorf("LatestPayment = %+v, %v, %v", p, ok, err)
	}
	if err := h.RetryPayment(ctx, "5551", 2, "abcdefghijklmnopqrstuvwxy"); err != nil {
		t.Fatal(err)
	}
	if r := fake.last(t); r.key != "abcdefghijklmnopqrstuvwxy" || r.body["subscriptionId"] != 5551.0 || r.body["paymentNumber"] != 2.0 {
		t.Errorf("retry sent %+v", r)
	}

	// Listing goes page by page until a short one, or Helcim's 204.
	for _, count := range []int{0, 3, 100, 230} {
		fake.mu.Lock()
		fake.subscriptions, fake.requests = count, nil
		fake.mu.Unlock()
		subs, err := h.Subscriptions(ctx, "")
		if err != nil || len(subs) != count {
			t.Fatalf("%d subscriptions: got %d, %v", count, len(subs), err)
		}
		if count > 0 && (subs[0].FailedPayments || subs[0].Status != "active" || subs[0].NextBilling == nil) {
			t.Errorf("subscription read as %+v", subs[0])
		}
	}
	if _, err := h.Subscriptions(ctx, "CST7"); err != nil || !strings.Contains(fake.last(t).query, "customerCode=CST7") {
		t.Errorf("by customer: %v, %s", err, fake.last(t).query)
	}

	// Refusals are ErrProviderUnavailable with Helcim's codes, never its
	// messages, which can repeat what was sent.
	fake.mu.Lock()
	fake.status = http.StatusBadRequest
	fake.mu.Unlock()
	_, err = h.CreateCustomer(ctx, Customer{Name: "Example"})
	if !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), "owner@example.test") || !strings.Contains(err.Error(), "ERR_VALIDATION_FAILED") {
		t.Errorf("err = %v", err)
	}
	down := NewHelcim("notARealHelcimToken0000", "http://127.0.0.1:1")
	if _, err := down.Plan(ctx, "1001"); !errors.Is(err, ErrProviderUnavailable) {
		t.Errorf("Helcim down: %v", err)
	}
}

func TestCheckPlans(t *testing.T) {
	_, h := newFake(t)
	if err := CheckPlans(t.Context(), h, Plans{Monthly: "1001", Yearly: "1002"}); err != nil {
		t.Errorf("good plans: %v", err)
	}
	for name, plans := range map[string]Plans{
		"a cycle plan":            {Monthly: "1003"},
		"in US dollars":           {Monthly: "1004"},
		"every three months":      {Monthly: "1005"},
		"inactive":                {Monthly: "1006"},
		"bank only":               {Monthly: "1007"},
		"a monthly plan, yearly":  {Yearly: "1001"},
		"a yearly plan, monthly":  {Monthly: "1002"},
		"not a plan in Helcim":    {Monthly: "1999"},
		"not a Helcim id at all":  {Monthly: "plan_x"},
		"one good, one bad plan":  {Monthly: "1001", Yearly: "1003"},
		"a good one in the wrong": {Yearly: "1005"},
	} {
		if err := CheckPlans(t.Context(), h, plans); !errors.Is(err, ErrPlanMismatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	down := NewHelcim("notARealHelcimToken0000", "http://127.0.0.1:1")
	if err := CheckPlans(t.Context(), down, Plans{Monthly: "1001"}); !errors.Is(err, ErrProviderUnavailable) {
		t.Errorf("Helcim down: %v", err)
	}
}

func TestStandIn(t *testing.T) {
	s, err := NewStandIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	now := at("2027-01-10 09:00:00")
	s.Now = func() time.Time { return now }
	if err := CheckPlans(ctx, s, Plans{Monthly: "anything"}); err != nil {
		t.Errorf("stand-in CheckPlans: %v", err)
	}
	code, err := s.CreateCustomer(ctx, Customer{TenantID: uuid.New(), Name: "Example"})
	if err != nil || !customerCodeShape.MatchString(code) {
		t.Fatalf("CreateCustomer = %q, %v", code, err)
	}
	token, err := s.StartCheck(ctx, code, "en")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := s.Transaction(ctx, token)
	if err != nil || !tr.approvedCheck() || tr.CustomerCode != code || !tr.Created.Equal(now) {
		t.Errorf("the stand-in's transaction = %+v, %v", tr, err)
	}
	if _, err := s.Transaction(ctx, "standin-unknown"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown transaction: %v", err)
	}

	// Starting today, the next billing is a month on; later, on the day.
	today, err := s.Subscribe(ctx, NewSubscription{PlanID: "1", CustomerCode: code, Start: dayOf(now)}, "")
	if err != nil || today.NextBilling == nil || today.NextBilling.In(helcimZone).Format(time.DateOnly) != "2027-02-10" {
		t.Fatalf("today = %+v, %v", today, err)
	}
	later, err := s.Subscribe(ctx, NewSubscription{PlanID: "2", CustomerCode: code, Start: dayOf(now).AddDate(0, 0, 5)}, "")
	if err != nil || later.NextBilling.In(helcimZone).Format(time.DateOnly) != "2027-01-15" {
		t.Fatalf("later = %+v, %v", later, err)
	}
	if subs, err := s.Subscriptions(ctx, code); err != nil || len(subs) != 2 {
		t.Errorf("the customer's subscriptions: %d, %v", len(subs), err)
	}
	if subs, err := s.Subscriptions(ctx, "STANDINnobody"); err != nil || len(subs) != 0 {
		t.Errorf("another customer's: %d, %v", len(subs), err)
	}

	if err := s.SetSubscription(today.ID, "active", "declined"); err != nil {
		t.Fatal(err)
	}
	p, ok, err := s.LatestPayment(ctx, today.ID)
	if err != nil || !ok || !p.failed() {
		t.Fatalf("LatestPayment = %+v, %v, %v", p, ok, err)
	}
	if err := s.RetryPayment(ctx, today.ID, p.Number, ""); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := s.LatestPayment(ctx, today.ID); p.failed() {
		t.Error("a retried payment still failed")
	}
	if err := s.RetryPayment(ctx, today.ID, p.Number, ""); !errors.Is(err, ErrProviderUnavailable) {
		t.Errorf("retrying an approved payment: %v", err)
	}
	if err := s.Cancel(ctx, later.ID); err != nil {
		t.Fatal(err)
	}
	subs, _ := s.Subscriptions(ctx, "")
	for _, sub := range subs {
		if sub.ID == later.ID && sub.Status != "cancelled" {
			t.Errorf("cancelled = %+v", sub)
		}
	}
}

func TestSetup(t *testing.T) {
	if p, err := Setup(Settings{}); p != nil || err != nil || Mode(p) != "off" {
		t.Errorf("neither = %v, %v", p, err)
	}
	if p, err := Setup(Settings{Token: "notARealHelcimToken0000"}); err != nil || Mode(p) != "helcim" {
		t.Errorf("token = %v, %v", Mode(p), err)
	}
	if p, err := Setup(Settings{Dir: t.TempDir()}); err != nil || Mode(p) != "stand-in" {
		t.Errorf("folder = %v, %v", Mode(p), err)
	}
}

func TestWebhookSignature(t *testing.T) {
	const verifier = "bm90QVJlYWxWZXJpZmllcjAwMDA="
	now := time.Unix(1_800_000_000, 0)
	ts := strconv.FormatInt(now.Unix(), 10)
	body := []byte(`{"id":"25764674","type":"cardTransaction"}`)
	sig := SignWebhook(verifier, "msg_1", ts, body)
	if !verifyWebhook(verifier, "msg_1", ts, sig, body, now) {
		t.Fatal("a good signature was refused")
	}
	if !verifyWebhook("whsec_"+verifier, "msg_1", ts, "v2,bm9wZQ== "+sig, body, now.Add(4*time.Minute)) {
		t.Error("a good signature among others, with the whsec_ prefix, was refused")
	}
	for name, c := range map[string]struct {
		verifier, id, ts, sig string
		body                  []byte
		at                    time.Time
	}{
		"another body":     {verifier, "msg_1", ts, sig, []byte(`{"id":"1","type":"cardTransaction"}`), now},
		"another id":       {verifier, "msg_2", ts, sig, body, now},
		"another verifier": {"b3RoZXJWZXJpZmllcjAwMDAwMA==", "msg_1", ts, sig, body, now},
		"too old":          {verifier, "msg_1", ts, sig, body, now.Add(6 * time.Minute)},
		"from the future":  {verifier, "msg_1", ts, sig, body, now.Add(-6 * time.Minute)},
		"no signature":     {verifier, "msg_1", ts, "", body, now},
		"no id":            {verifier, "", ts, sig, body, now},
		"not a timestamp":  {verifier, "msg_1", "soon", sig, body, now},
		"not base64":       {"not base64!", "msg_1", ts, sig, body, now},
	} {
		if verifyWebhook(c.verifier, c.id, c.ts, c.sig, c.body, c.at) {
			t.Errorf("%s: accepted", name)
		}
	}
}
