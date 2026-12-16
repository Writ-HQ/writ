// Package helcim talks to Helcim's API: for Writ's own billing, with
// Writ's token (decision 0087), and for a workspace's payments, with the
// workspace's own token (decision 0088). It holds the parts both use: the
// HTTP client, Helcim's shapes, and card transactions. Every call is made
// by Writ's server; card details never pass through it.
package helcim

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

// API is Helcim's API.
const API = "https://api.helcim.com/v2"

// Errors. ErrRefused (a token Helcim does not accept, or one without the
// permission asked for) also matches ErrUnavailable.
var (
	ErrNotFound    = errors.New("helcim: not found")
	ErrUnavailable = errors.New("helcim: not answering")
	ErrRefused     = errors.New("helcim: the token was refused")
)

// IDShape is Helcim's numeric ids: transactions, plans, subscriptions.
var IDShape = regexp.MustCompile(`^[0-9]{1,20}$`)

// Zone is Helcim's own time zone: its dates and times are Mountain time.
var Zone = mustLoad("America/Edmonton")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// ParseTime reads Helcim's "2006-01-02 15:04:05", in its time zone.
func ParseTime(s string) (time.Time, bool) {
	t, err := time.ParseInLocation(time.DateTime, strings.TrimSpace(s), Zone)
	if err != nil || t.Year() < 2000 {
		return time.Time{}, false
	}
	return t, true
}

// Client calls Helcim's API. The token is given with each call: Writ's
// own for billing, a workspace's for its payments.
type Client struct {
	base string
	http *http.Client
}

// New returns a client; base "" is Helcim's own API (tests pass another).
func New(base string) *Client {
	if base == "" {
		base = API
	}
	return &Client{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 20 * time.Second}}
}

// Do sends a request with the token and decodes a 2xx answer into out
// (unless nil). A 204 leaves out as it is. A 404 is ErrNotFound; 401 and
// 403 are ErrRefused; any other refusal is ErrUnavailable. Errors name
// the status and Helcim's error codes, never its messages, which can
// repeat what was sent.
func (c *Client) Do(ctx context.Context, token, method, path string, query url.Values, body any, key string, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Api-Token", token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s %s: %w", ErrUnavailable, method, path, errors.Unwrap(err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("%w: reading Helcim's answer: %w", ErrUnavailable, err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s %s", ErrNotFound, method, path)
	case resp.StatusCode == http.StatusNoContent:
		return nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %w: %s %s: Helcim answered %d%s", ErrUnavailable, ErrRefused, method, path, resp.StatusCode, errorCodes(data))
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("%w: %s %s: Helcim answered %d%s", ErrUnavailable, method, path, resp.StatusCode, errorCodes(data))
	case out == nil:
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %s %s: Helcim's answer is not what Writ reads", ErrUnavailable, method, path)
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

// One unwraps a single record that Helcim may send bare, in a list, or
// under "data".
func One(raw json.RawMessage) json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			return One(list[0])
		}
		return nil
	}
	var wrapped struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Data) > 0 && string(wrapped.Data) != "null" {
		return One(wrapped.Data)
	}
	return raw
}

// Many unwraps a list that Helcim may send bare or under "data".
func Many(raw json.RawMessage) []json.RawMessage {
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

// ConnectionTest checks a token: nil when Helcim accepts it.
func (c *Client) ConnectionTest(ctx context.Context, token string) error {
	return c.Do(ctx, token, http.MethodGet, "/connection-test", nil, nil, "", nil)
}

// Initialize starts a HelcimPay.js checkout and returns its checkout
// token. Writ does not keep Helcim's secret token: it reads the
// transaction back instead.
func (c *Client) Initialize(ctx context.Context, token string, body map[string]any) (string, error) {
	var out struct {
		CheckoutToken string `json:"checkoutToken"`
	}
	if err := c.Do(ctx, token, http.MethodPost, "/helcim-pay/initialize", nil, body, "", &out); err != nil {
		return "", err
	}
	if out.CheckoutToken == "" || len(out.CheckoutToken) > 200 {
		return "", fmt.Errorf("%w: Helcim gave no checkout token", ErrUnavailable)
	}
	return out.CheckoutToken, nil
}

// Transaction is the part of a card transaction Writ reads.
type Transaction struct {
	ID     string
	Status string
	// Type is purchase, preauth or verify.
	Type string
	// Amount is as Helcim gives it, in dollars: "25.00".
	Amount       string
	Currency     string
	CustomerCode string
	// CardType is Helcim's brand code (VI, MC, ...).
	CardType string
	// CardNumber is the first six and last four digits.
	CardNumber     string
	CardHolderName string
	InvoiceNumber  string
	Created        time.Time
}

// Approved reports whether Helcim approved it. Its documentation spells
// approval both ways.
func (t Transaction) Approved() bool {
	status := strings.ToUpper(t.Status)
	return status == "APPROVED" || status == "APPROVAL"
}

var amountShape = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,2})?$`)

// Cents is the amount in cents, if it is one.
func (t Transaction) Cents() (int64, bool) { return cents(t.Amount) }

// cents reads an amount in dollars as Helcim gives it ("25", "25.5",
// "25.00") in cents.
func cents(amount string) (int64, bool) {
	a := strings.TrimSpace(amount)
	if !amountShape.MatchString(a) {
		return 0, false
	}
	whole, frac, _ := strings.Cut(a, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	d, err1 := strconv.ParseInt(whole, 10, 64)
	c, err2 := strconv.ParseInt(frac, 10, 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return d*100 + c, true
}

// helcimTransaction is Helcim's transaction as it sends it.
type helcimTransaction struct {
	TransactionID  json.Number     `json:"transactionId"`
	Status         string          `json:"status"`
	Type           string          `json:"type"`
	Amount         json.RawMessage `json:"amount"`
	Currency       string          `json:"currency"`
	CustomerCode   string          `json:"customerCode"`
	CardType       string          `json:"cardType"`
	CardNumber     string          `json:"cardNumber"`
	CardHolderName string          `json:"cardHolderName"`
	InvoiceNumber  string          `json:"invoiceNumber"`
	DateCreated    string          `json:"dateCreated"`
}

func decodeTransaction(raw json.RawMessage) (Transaction, error) {
	var t helcimTransaction
	if err := json.Unmarshal(raw, &t); err != nil {
		return Transaction{}, fmt.Errorf("%w: Helcim's transaction is not what Writ reads", ErrUnavailable)
	}
	created, _ := ParseTime(t.DateCreated)
	return Transaction{
		ID: t.TransactionID.String(), Status: t.Status, Type: t.Type, Amount: strings.Trim(string(t.Amount), `" `),
		Currency: t.Currency, CustomerCode: t.CustomerCode, CardType: t.CardType, CardNumber: t.CardNumber,
		CardHolderName: t.CardHolderName, InvoiceNumber: t.InvoiceNumber, Created: created,
	}, nil
}

// Transaction reads a card transaction.
func (c *Client) Transaction(ctx context.Context, token, id string) (Transaction, error) {
	if !IDShape.MatchString(id) {
		return Transaction{}, ErrNotFound
	}
	var raw json.RawMessage
	if err := c.Do(ctx, token, http.MethodGet, "/card-transactions/"+id, nil, nil, "", &raw); err != nil {
		return Transaction{}, err
	}
	return decodeTransaction(One(raw))
}

// TransactionsByInvoice lists the card transactions made for an invoice
// number; none is an empty list.
func (c *Client) TransactionsByInvoice(ctx context.Context, token, invoiceNumber string) ([]Transaction, error) {
	var raw json.RawMessage
	q := url.Values{"invoiceNumber": {invoiceNumber}, "limit": {"100"}}
	err := c.Do(ctx, token, http.MethodGet, "/card-transactions", q, nil, "", &raw)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Transaction
	for _, item := range Many(raw) {
		t, err := decodeTransaction(item)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}
