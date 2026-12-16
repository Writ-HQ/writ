package payments

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/helcim"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
)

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
	in := PaymentInput{AmountCents: MaxAmountCents, Kind: OneOff, Description: " Spring appeal "}
	if err := checkInput(&in); err != nil || in.Description != "Spring appeal" || in.Language != "en" {
		t.Errorf("checked = %+v, %v", in, err)
	}
	if in := (PaymentInput{AmountCents: MaxAmountCents + 1, Kind: OneOff, Description: "x"}); checkInput(&in) == nil {
		t.Error("more than $100,000 taken")
	}
	// Monthly payments wait for Helcim's (decision 0088, step 3).
	var invalidErr *InvalidError
	if in := (PaymentInput{AmountCents: 100, Kind: Monthly, Description: "x"}); !errors.As(checkInput(&in), &invalidErr) || invalidErr.Field != "kind" {
		t.Error("a monthly payment was taken")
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

func testSealer(t *testing.T, fill byte) *Sealer {
	t.Helper()
	s, err := NewSealer([]byte(strings.Repeat(string(rune(fill)), KeySize)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSealer(t *testing.T) {
	s := testSealer(t, 'a')
	tenant, account := uuid.New(), uuid.New()
	sealed, err := s.Seal("notARealHelcimToken0000", tenant, account)
	if err != nil || strings.Contains(string(sealed), "notARealHelcimToken") {
		t.Fatalf("Seal = %q, %v", sealed, err)
	}
	if got, err := s.Open(sealed, tenant, account); err != nil || got != "notARealHelcimToken0000" {
		t.Errorf("Open = %q, %v", got, err)
	}
	// Bound to its workspace and row, and to the key.
	if _, err := s.Open(sealed, uuid.New(), account); err == nil {
		t.Error("opened for another workspace")
	}
	if _, err := s.Open(sealed, tenant, uuid.New()); err == nil {
		t.Error("opened for another account")
	}
	if _, err := testSealer(t, 'b').Open(sealed, tenant, account); err == nil {
		t.Error("opened with another key")
	}
	if _, err := NewSealer([]byte("short")); err == nil {
		t.Error("a short key was taken")
	}
	if _, err := ParseKey("bm90LWEta2V5"); err == nil {
		t.Error("a short PAYMENTS_TOKEN_KEY was taken")
	}
}

func TestLinkToken(t *testing.T) {
	s := testSealer(t, 'a')
	tenant, payment := uuid.New(), uuid.New()
	token := s.LinkToken(tenant, payment)
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{20,128}$`).MatchString(token) || token != s.LinkToken(tenant, payment) {
		t.Fatalf("token %q is not the API's shape, or not the same twice", token)
	}
	if gotTenant, gotPayment, err := s.ParseLink(token); err != nil || gotTenant != tenant || gotPayment != payment {
		t.Errorf("ParseLink = %v, %v, %v", gotTenant, gotPayment, err)
	}
	// Changing any character, or another key's token, names nothing.
	flipped := []byte(token)
	flipped[len(flipped)/2] ^= 1
	for name, bad := range map[string]string{
		"changed": string(flipped), "short": token[:40], "empty": "", "not base64": strings.Repeat("!", 64),
		"another key": testSealer(t, 'b').LinkToken(tenant, payment),
	} {
		if _, _, err := s.ParseLink(bad); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestInvoiceNumber(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	shape := regexp.MustCompile(`^WRIT-[0-9A-F]{12}$`) // payment_checkouts_invoice_number_shape
	if !shape.MatchString(invoiceNumber(a)) || invoiceNumber(a) == invoiceNumber(b) {
		t.Errorf("invoice numbers %q and %q", invoiceNumber(a), invoiceNumber(b))
	}
}

func TestCheckPayer(t *testing.T) {
	p := Payer{Name: " Sam Rivera ", Email: " sam@example.test "}
	if err := checkPayer(&p); err != nil || p.Name != "Sam Rivera" || p.Email != "sam@example.test" {
		t.Errorf("checked = %+v, %v", p, err)
	}
	if p := (Payer{Email: "sam@example.test"}); checkPayer(&p) != nil {
		t.Error("a payer without a name was refused")
	}
	for field, p := range map[string]Payer{
		"payer_email": {Name: "Sam"},
		"payer_name":  {Name: "Sam\nRivera", Email: "sam@example.test"},
	} {
		var invalidErr *InvalidError
		if err := checkPayer(&p); !errors.As(err, &invalidErr) || invalidErr.Field != field {
			t.Errorf("%s: err = %v", field, err)
		}
	}
	for _, email := range []string{"sam", "Sam <sam@example.test>", "sam@example.test, kim@example.test", strings.Repeat("a", 320) + "@example.test"} {
		if p := (Payer{Email: email}); checkPayer(&p) == nil {
			t.Errorf("email %q taken", email)
		}
	}
	if p := (Payer{Name: strings.Repeat("é", 301), Email: "sam@example.test"}); checkPayer(&p) == nil {
		t.Error("a long name was taken")
	}
}

func TestHoldsUp(t *testing.T) {
	began := time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC)
	attempt := paymentsdb.PaymentCheckout{InvoiceNumber: "WRIT-0123456789AB", CreatedAt: began}
	good := helcim.Transaction{
		ID: "17701631", Status: "APPROVED", Type: "purchase", Amount: "25.00", Currency: "CAD",
		InvoiceNumber: "WRIT-0123456789AB", Created: began.Add(2 * time.Minute).In(helcim.Zone),
	}
	if !holdsUp(good, attempt, 2500) {
		t.Fatal("a good transaction did not hold up")
	}
	for name, change := range map[string]func(*helcim.Transaction){
		"declined":       func(x *helcim.Transaction) { x.Status = "DECLINED" },
		"a verify":       func(x *helcim.Transaction) { x.Type = "verify" },
		"a preauth":      func(x *helcim.Transaction) { x.Type = "preauth" },
		"US dollars":     func(x *helcim.Transaction) { x.Currency = "USD" },
		"less":           func(x *helcim.Transaction) { x.Amount = "24.99" },
		"not an amount":  func(x *helcim.Transaction) { x.Amount = "25,00" },
		"another invoce": func(x *helcim.Transaction) { x.InvoiceNumber = "WRIT-0123456789AC" },
		"made before":    func(x *helcim.Transaction) { x.Created = began.Add(-11 * time.Minute) },
		"no date":        func(x *helcim.Transaction) { x.Created = time.Time{} },
		"no id":          func(x *helcim.Transaction) { x.ID = "" },
	} {
		bad := good
		change(&bad)
		if holdsUp(bad, attempt, 2500) {
			t.Errorf("%s held up", name)
		}
	}
	// Helcim's clock may be a little behind Writ's.
	early := good
	early.Created = began.Add(-5 * time.Minute)
	if !holdsUp(early, attempt, 2500) {
		t.Error("a transaction a few minutes early did not hold up")
	}
}

// fakeHelcim answers as Helcim's API does, and keeps what it was sent.
type fakeHelcim struct {
	mu       sync.Mutex
	requests []fakeRequest
	status   int
}

type fakeRequest struct {
	method, path, query, token string
	body                       map[string]any
}

func (f *fakeHelcim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(data, &body)
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Api-Token"), body})
	status := f.status
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if status != 0 {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"errors":"No access permission for sam@example.test"}`)
		return
	}
	transaction := `{"transactionId":17701631,"status":"APPROVED","type":"purchase","amount":25,"currency":"CAD",` +
		`"cardHolderName":"Sam Rivera","cardNumber":"4111111111","invoiceNumber":"WRIT-0123456789AB","dateCreated":"2026-12-16 11:02:00"}`
	switch r.URL.Path {
	case "/connection-test":
		_, _ = io.WriteString(w, `{"message":"Connection Successful"}`)
	case "/helcim-pay/initialize":
		_, _ = io.WriteString(w, `{"checkoutToken":"49702e8e38d5db9226b54f","secretToken":"notARealSecret"}`)
	case "/card-transactions/17701631":
		_, _ = io.WriteString(w, transaction)
	case "/card-transactions":
		_, _ = io.WriteString(w, "["+transaction+"]")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeHelcim) last(t *testing.T) fakeRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("nothing was sent to Helcim")
	}
	return f.requests[len(f.requests)-1]
}

func TestHelcim(t *testing.T) {
	fake := &fakeHelcim{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	h := NewHelcim(server.URL)
	ctx := t.Context()
	const token = "notARealWorkspaceToken0"

	if err := h.Check(ctx, token); err != nil || fake.last(t).path != "/connection-test" || fake.last(t).token != token {
		t.Errorf("Check = %v, %+v", err, fake.last(t))
	}

	checkout, err := h.StartPurchase(ctx, token, Purchase{AmountCents: 2500, Description: "Spring appeal", InvoiceNumber: "WRIT-0123456789AB", Language: "fr"})
	if err != nil || checkout != "49702e8e38d5db9226b54f" {
		t.Fatalf("StartPurchase = %q, %v", checkout, err)
	}
	req := fake.last(t)
	if req.token != token || req.body["paymentType"] != "purchase" || req.body["amount"] != 25.0 || req.body["currency"] != "CAD" ||
		req.body["language"] != "fr" {
		t.Errorf("purchase = %+v", req)
	}
	invoice, _ := req.body["invoiceRequest"].(map[string]any)
	items, _ := invoice["lineItems"].([]any)
	if invoice["invoiceNumber"] != "WRIT-0123456789AB" || len(items) != 1 {
		t.Fatalf("invoice = %+v", invoice)
	}
	if item := items[0].(map[string]any); item["description"] != "Spring appeal" || item["quantity"] != 1.0 ||
		item["price"] != 25.0 || item["total"] != 25.0 {
		t.Errorf("line = %+v", item)
	}

	got, err := h.Transaction(ctx, token, "17701631")
	if err != nil || got.ID != "17701631" || !got.Approved() || got.InvoiceNumber != "WRIT-0123456789AB" ||
		!got.Created.Equal(time.Date(2026, 12, 16, 11, 2, 0, 0, helcim.Zone)) {
		t.Errorf("Transaction = %+v, %v", got, err)
	}
	if cents, ok := got.Cents(); !ok || cents != 2500 {
		t.Errorf("Cents = %d, %v", cents, ok)
	}
	if _, err := h.Transaction(ctx, token, "999"); !errors.Is(err, errNoTransaction) {
		t.Errorf("unknown transaction: err = %v", err)
	}
	list, err := h.TransactionsByInvoice(ctx, token, "WRIT-0123456789AB")
	if err != nil || len(list) != 1 || !strings.Contains(fake.last(t).query, "invoiceNumber=WRIT-0123456789AB") {
		t.Errorf("TransactionsByInvoice = %+v, %v, %s", list, err, fake.last(t).query)
	}

	// A token Helcim refuses is ErrTokenRefused, without Helcim's message,
	// which can repeat what was sent.
	fake.status = http.StatusUnauthorized
	err = h.Check(ctx, token)
	if !errors.Is(err, ErrTokenRefused) || !errors.Is(err, ErrProviderUnavailable) || strings.Contains(err.Error(), "sam@example.test") {
		t.Errorf("refused: err = %v", err)
	}
	fake.status = http.StatusInternalServerError
	if _, err := h.StartPurchase(ctx, token, Purchase{AmountCents: 100}); !errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrTokenRefused) {
		t.Errorf("unavailable: err = %v", err)
	}
}

func TestDollars(t *testing.T) {
	for cents, want := range map[int64]string{100: "1.00", 2505: "25.05", 10_000_000: "100000.00"} {
		if got := dollars(cents); string(got) != want {
			t.Errorf("dollars(%d) = %s, want %s", cents, got, want)
		}
	}
}

func TestSetup(t *testing.T) {
	key := "YWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWE=" // 32 bytes of "a"
	if p, s, err := Setup(Settings{}); p != nil || s != nil || err != nil {
		t.Errorf("neither = %v, %v, %v", p, s, err)
	}
	if _, _, err := Setup(Settings{Dir: t.TempDir()}); err == nil {
		t.Error("a folder without a key was taken")
	}
	if _, _, err := Setup(Settings{TokenKey: "c2hvcnQ="}); err == nil { //nolint:gosec // fictional
		t.Error("a short key was taken")
	}
	if p, s, err := Setup(Settings{TokenKey: key}); err != nil || s == nil || Mode(p) != "helcim" {
		t.Errorf("key = %v, %v", Mode(p), err)
	}
	if p, s, err := Setup(Settings{TokenKey: key, Dir: t.TempDir()}); err != nil || s == nil || Mode(p) != "stand-in" {
		t.Errorf("folder = %v, %v", Mode(p), err)
	}
	if Mode(nil) != "off" {
		t.Error("no provider is not off")
	}
}

func TestStandIn(t *testing.T) {
	s, err := NewStandIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, token := range []string{"short", "a-token-the-stand-in-refused"} {
		if err := s.Check(ctx, token); !errors.Is(err, ErrTokenRefused) {
			t.Errorf("token %q: err = %v", token, err)
		}
	}
	const token = "notARealWorkspaceToken0"
	if err := s.Check(ctx, token); err != nil {
		t.Errorf("Check = %v", err)
	}
	purchase := Purchase{AmountCents: 2500, Description: "Spring appeal", InvoiceNumber: "WRIT-0123456789AB", Language: "en"}
	id, err := s.StartPurchase(ctx, token, purchase)
	if err != nil || !helcim.IDShape.MatchString(id) {
		t.Fatalf("StartPurchase = %q, %v", id, err)
	}
	// Not paid until the form is filled in.
	if list, err := s.TransactionsByInvoice(ctx, token, purchase.InvoiceNumber); err != nil || len(list) != 0 {
		t.Errorf("before paying = %+v, %v", list, err)
	}
	got, err := s.Transaction(ctx, token, id)
	if err != nil || got.ID != id || !got.Approved() || got.InvoiceNumber != purchase.InvoiceNumber || got.Amount != "25.00" {
		t.Errorf("Transaction = %+v, %v", got, err)
	}
	if list, err := s.TransactionsByInvoice(ctx, token, purchase.InvoiceNumber); err != nil || len(list) != 1 {
		t.Errorf("after paying = %+v, %v", list, err)
	}
	if _, err := s.Transaction(ctx, token, "123"); !errors.Is(err, errNoTransaction) {
		t.Errorf("unknown: err = %v", err)
	}

	declined, _ := s.StartPurchase(ctx, token, purchase)
	if err := s.Decline(declined); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Transaction(ctx, token, declined); err != nil || got.Approved() {
		t.Errorf("declined = %+v, %v", got, err)
	}
	paid, _ := s.StartPurchase(ctx, token, purchase)
	if err := s.SetPaid(paid); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.TransactionsByInvoice(ctx, token, purchase.InvoiceNumber); len(list) != 3 {
		t.Errorf("found %d of the invoice's transactions, want 3", len(list))
	}
}
