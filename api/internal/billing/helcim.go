package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// helcimAPI is Helcim's API (decision 0087).
const helcimAPI = "https://api.helcim.com/v2"

// pageSize is the most Helcim's Recurring API lists at once.
const pageSize = 100

// maxPages bounds a listing: 100 pages of 100 subscriptions.
const maxPages = 100

var helcimIDShape = regexp.MustCompile(`^[0-9]{1,20}$`)

// Helcim is the provider on Writ's own Helcim account, through its API
// token. Every call is made by Writ's server; card details never pass
// through it.
type Helcim struct {
	token string
	base  string
	http  *http.Client
}

// NewHelcim returns the provider; base "" is Helcim's own API (tests pass
// another).
func NewHelcim(token, base string) *Helcim {
	if base == "" {
		base = helcimAPI
	}
	return &Helcim{token: token, base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 20 * time.Second}}
}

// do sends a request and decodes a 2xx answer into out (unless nil). A
// 204 leaves out as it is. A 404 is ErrNotFound; any other refusal is
// ErrProviderUnavailable naming the status and Helcim's error codes,
// never its messages, which can repeat what was sent.
func (h *Helcim) do(ctx context.Context, method, path string, query url.Values, body any, key string, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	target := h.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Api-Token", h.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := h.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s %s: %w", ErrProviderUnavailable, method, path, errors.Unwrap(err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("%w: reading Helcim's answer: %w", ErrProviderUnavailable, err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s %s", ErrNotFound, method, path)
	case resp.StatusCode == http.StatusNoContent:
		return nil
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("%w: %s %s: Helcim answered %d%s", ErrProviderUnavailable, method, path, resp.StatusCode, errorCodes(data))
	case out == nil:
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %s %s: Helcim's answer is not what Writ reads", ErrProviderUnavailable, method, path)
	}
	return nil
}

// errorCodes lists the keys of Helcim's errors object, which are error
// codes or field names: " (ERR_VALIDATION_FAILED)". Messages are left
// out.
func errorCodes(data []byte) string {
	var body struct {
		Errors json.RawMessage `json:"errors"`
	}
	var codes map[string]json.RawMessage
	if json.Unmarshal(data, &body) != nil || json.Unmarshal(body.Errors, &codes) != nil || len(codes) == 0 {
		return ""
	}
	keys := make([]string, 0, len(codes))
	for k := range codes {
		if len(k) <= 60 {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return " (" + strings.Join(keys, ", ") + ")"
}

// one unwraps a single record that Helcim may send bare, in a list, or
// under "data".
func one(raw json.RawMessage) json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			return one(list[0])
		}
		return nil
	}
	var wrapped struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Data) > 0 && string(wrapped.Data) != "null" {
		return one(wrapped.Data)
	}
	return raw
}

// many unwraps a list that Helcim may send bare or under "data".
func many(raw json.RawMessage) []json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	if raw[0] != '[' {
		var wrapped struct {
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(raw, &wrapped) != nil {
			return nil
		}
		raw = wrapped.Data
	}
	var list []json.RawMessage
	_ = json.Unmarshal(raw, &list)
	return list
}

// CreateCustomer makes a customer with the workspace's name only; Helcim
// gives it a code.
func (h *Helcim) CreateCustomer(ctx context.Context, c Customer) (string, error) {
	var out struct {
		CustomerCode string `json:"customerCode"`
	}
	if err := h.do(ctx, http.MethodPost, "/customers", nil, map[string]any{"businessName": c.Name}, "", &out); err != nil {
		return "", err
	}
	if !customerCodeShape.MatchString(out.CustomerCode) {
		return "", fmt.Errorf("%w: Helcim's customer code is not one Writ keeps", ErrProviderUnavailable)
	}
	return out.CustomerCode, nil
}

// StartCheck initializes HelcimPay.js for a verify. Writ does not keep
// Helcim's secret token: it reads the transaction back instead.
func (h *Helcim) StartCheck(ctx context.Context, customerCode, language string) (string, error) {
	var out struct {
		CheckoutToken string `json:"checkoutToken"`
	}
	err := h.do(ctx, http.MethodPost, "/helcim-pay/initialize", nil, map[string]any{
		"paymentType": "verify", "amount": 0, "currency": "CAD", "customerCode": customerCode,
		"setAsDefaultPaymentMethod": 1, "hideExistingPaymentDetails": 1, "language": language,
	}, "", &out)
	if err != nil {
		return "", err
	}
	if out.CheckoutToken == "" || len(out.CheckoutToken) > 200 {
		return "", fmt.Errorf("%w: Helcim gave no checkout token", ErrProviderUnavailable)
	}
	return out.CheckoutToken, nil
}

// Transaction reads a card transaction.
func (h *Helcim) Transaction(ctx context.Context, id string) (Transaction, error) {
	if !helcimIDShape.MatchString(id) {
		return Transaction{}, ErrNotFound
	}
	var raw json.RawMessage
	if err := h.do(ctx, http.MethodGet, "/card-transactions/"+id, nil, nil, "", &raw); err != nil {
		return Transaction{}, err
	}
	var t struct {
		TransactionID json.Number `json:"transactionId"`
		Status        string      `json:"status"`
		Type          string      `json:"type"`
		CustomerCode  string      `json:"customerCode"`
		CardType      string      `json:"cardType"`
		CardNumber    string      `json:"cardNumber"`
		DateCreated   string      `json:"dateCreated"`
	}
	if err := json.Unmarshal(one(raw), &t); err != nil {
		return Transaction{}, fmt.Errorf("%w: Helcim's transaction is not what Writ reads", ErrProviderUnavailable)
	}
	created, _ := parseTime(t.DateCreated)
	return Transaction{
		ID: t.TransactionID.String(), Status: t.Status, Type: t.Type, CustomerCode: t.CustomerCode,
		CardType: t.CardType, CardNumber: t.CardNumber, Created: created,
	}, nil
}

// Plan reads a payment plan.
func (h *Helcim) Plan(ctx context.Context, id string) (PaymentPlan, error) {
	if !helcimIDShape.MatchString(id) {
		return PaymentPlan{}, ErrNotFound
	}
	var raw json.RawMessage
	if err := h.do(ctx, http.MethodGet, "/payment-plans/"+id, nil, nil, "", &raw); err != nil {
		return PaymentPlan{}, err
	}
	var p struct {
		ID              json.Number `json:"id"`
		Type            string      `json:"type"`
		Status          string      `json:"status"`
		Currency        string      `json:"currency"`
		BillingPeriod   string      `json:"billingPeriod"`
		Increments      int         `json:"billingPeriodIncrements"`
		PaymentMethod   string      `json:"paymentMethod"`
		RecurringAmount json.Number `json:"recurringAmount"`
	}
	if err := json.Unmarshal(one(raw), &p); err != nil {
		return PaymentPlan{}, fmt.Errorf("%w: Helcim's payment plan is not what Writ reads", ErrProviderUnavailable)
	}
	return PaymentPlan{
		ID: p.ID.String(), Type: p.Type, Status: p.Status, Currency: p.Currency, BillingPeriod: p.BillingPeriod,
		Increments: p.Increments, PaymentMethod: p.PaymentMethod, RecurringAmount: p.RecurringAmount,
	}, nil
}

// helcimSubscription is Helcim's subscription, with its payments where
// Helcim includes them.
type helcimSubscription struct {
	ID                json.Number     `json:"id"`
	CustomerCode      string          `json:"customerCode"`
	PaymentPlanID     json.Number     `json:"paymentPlanId"`
	Status            string          `json:"status"`
	DateBilling       string          `json:"dateBilling"`
	HasFailedPayments any             `json:"hasFailedPayments"`
	Payments          json.RawMessage `json:"payments"`
}

func (s helcimSubscription) toProvider() ProviderSubscription {
	return ProviderSubscription{
		ID: s.ID.String(), CustomerCode: s.CustomerCode, PlanID: s.PaymentPlanID.String(), Status: s.Status,
		NextBilling: parseDay(s.DateBilling), FailedPayments: truthy(s.HasFailedPayments),
	}
}

// truthy reads hasFailedPayments, which Helcim's documentation shows as
// "true", "false", "no" and a number.
func truthy(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case float64:
		return v > 0
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "", "false", "no", "0":
			return false
		}
		return true
	}
	return false
}

func decodeSubscription(raw json.RawMessage) (helcimSubscription, error) {
	var s helcimSubscription
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, fmt.Errorf("%w: Helcim's subscription is not what Writ reads", ErrProviderUnavailable)
	}
	return s, nil
}

// latestPayment is the payment with the highest number that Helcim has
// tried, not one still waiting.
func latestPayment(raw json.RawMessage) (Payment, bool) {
	var list []struct {
		PaymentNumber int    `json:"paymentNumber"`
		Status        string `json:"status"`
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		trimmed = append(append([]byte{'['}, trimmed...), ']')
	}
	if json.Unmarshal(trimmed, &list) != nil {
		return Payment{}, false
	}
	var out Payment
	var found bool
	for _, p := range list {
		if p.Status != "waiting" && p.PaymentNumber >= out.Number {
			out, found = Payment{Number: p.PaymentNumber, Status: p.Status}, true
		}
	}
	return out, found
}

// Subscribe starts a subscription that charges the customer's default
// card from s.Start.
func (h *Helcim) Subscribe(ctx context.Context, s NewSubscription, key string) (ProviderSubscription, error) {
	plan, err := strconv.ParseInt(s.PlanID, 10, 64)
	if err != nil {
		return ProviderSubscription{}, fmt.Errorf("billing: plan id %q is not Helcim's", s.PlanID)
	}
	var raw json.RawMessage
	err = h.do(ctx, http.MethodPost, "/subscriptions", nil, map[string]any{"subscriptions": []any{map[string]any{
		"dateActivated": s.Start.In(helcimZone).Format(time.DateOnly), "paymentPlanId": plan, "customerCode": s.CustomerCode,
		"recurringAmount": s.Amount, "paymentMethod": "card",
	}}}, key, &raw)
	if err != nil {
		return ProviderSubscription{}, err
	}
	sub, err := decodeSubscription(one(raw))
	if err != nil {
		return ProviderSubscription{}, err
	}
	out := sub.toProvider()
	if !helcimIDShape.MatchString(out.ID) {
		return ProviderSubscription{}, fmt.Errorf("%w: Helcim gave no subscription id", ErrProviderUnavailable)
	}
	// A charge made at once says whether it went through.
	if p, ok := latestPayment(sub.Payments); ok {
		out.FailedPayments = p.failed()
	}
	return out, nil
}

// Cancel cancels a subscription.
func (h *Helcim) Cancel(ctx context.Context, subscriptionID string) error {
	id, err := strconv.ParseInt(subscriptionID, 10, 64)
	if err != nil {
		return ErrNotFound
	}
	return h.do(ctx, http.MethodPatch, "/subscriptions", nil,
		map[string]any{"subscriptions": []any{map[string]any{"id": id, "status": "cancelled"}}}, "", nil)
}

// Subscriptions lists subscriptions, a page of 100 at a time.
func (h *Helcim) Subscriptions(ctx context.Context, customerCode string) ([]ProviderSubscription, error) {
	var out []ProviderSubscription
	for page := range maxPages {
		q := url.Values{"limit": {strconv.Itoa(pageSize)}, "offset": {strconv.Itoa(page * pageSize)}}
		if customerCode != "" {
			q.Set("customerCode", customerCode)
		}
		var raw json.RawMessage
		if err := h.do(ctx, http.MethodGet, "/subscriptions", q, nil, "", &raw); err != nil {
			if errors.Is(err, ErrNotFound) {
				return out, nil
			}
			return nil, err
		}
		list := many(raw)
		for _, item := range list {
			s, err := decodeSubscription(item)
			if err != nil {
				return nil, err
			}
			out = append(out, s.toProvider())
		}
		if len(list) < pageSize {
			return out, nil
		}
	}
	return out, nil
}

// LatestPayment reads the subscription with its payments.
func (h *Helcim) LatestPayment(ctx context.Context, subscriptionID string) (Payment, bool, error) {
	if !helcimIDShape.MatchString(subscriptionID) {
		return Payment{}, false, ErrNotFound
	}
	var raw json.RawMessage
	q := url.Values{"includeSubObjects": {"true"}}
	if err := h.do(ctx, http.MethodGet, "/subscriptions/"+subscriptionID, q, nil, "", &raw); err != nil {
		return Payment{}, false, err
	}
	sub, err := decodeSubscription(one(raw))
	if err != nil {
		return Payment{}, false, err
	}
	p, ok := latestPayment(sub.Payments)
	return p, ok, nil
}

// RetryPayment asks Helcim to process a declined payment again.
func (h *Helcim) RetryPayment(ctx context.Context, subscriptionID string, paymentNumber int, key string) error {
	id, err := strconv.ParseInt(subscriptionID, 10, 64)
	if err != nil {
		return ErrNotFound
	}
	return h.do(ctx, http.MethodPost, "/procedures/process-payment", nil,
		map[string]any{"subscriptionId": id, "paymentNumber": paymentNumber}, key, nil)
}
