package payments

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Writ-HQ/writ/api/internal/helcim"
)

// Provider is what Writ asks of Helcim for a workspace's payments
// (decision 0088). Every call is made with the workspace's own API token,
// so the money goes to its own account. Card details go to Helcim's form
// (HelcimPay.js) in the payer's browser, never to Writ.
type Provider interface {
	// Check asks Helcim whether it accepts a token: nil, or an error
	// matching ErrTokenRefused (and ErrProviderUnavailable).
	Check(ctx context.Context, token string) error
	// StartPurchase starts a HelcimPay.js purchase and returns its
	// checkout token, good for 60 minutes.
	StartPurchase(ctx context.Context, token string, p Purchase) (string, error)
	// Transaction reads a card transaction; errNoTransaction when Helcim
	// has none by that id.
	Transaction(ctx context.Context, token, id string) (helcim.Transaction, error)
	// TransactionsByInvoice lists the card transactions made for an
	// invoice number.
	TransactionsByInvoice(ctx context.Context, token, invoiceNumber string) ([]helcim.Transaction, error)

	// The rest are monthly payments (decision 0089).

	// MonthlyPlan returns a payment plan to start monthly payments on:
	// planID if Helcim still has it as one, or a new plan. An error
	// matching errPlanUnusable means the account cannot have one.
	MonthlyPlan(ctx context.Context, token, planID string) (string, error)
	// Subscribe starts monthly payments on a customer's kept card; key
	// makes a retry safe.
	Subscribe(ctx context.Context, token string, s helcim.NewSubscription, key string) (helcim.Subscription, error)
	// Subscription reads a subscription with its payments;
	// errNoSubscription when Helcim has none by that id.
	Subscription(ctx context.Context, token, id string) (helcim.Subscription, error)
	// SubscriptionsOf lists a customer's subscriptions.
	SubscriptionsOf(ctx context.Context, token, customerCode string) ([]helcim.Subscription, error)
	// CancelSubscription stops a subscription; errNoSubscription when
	// Helcim has none by that id.
	CancelSubscription(ctx context.Context, token, id string) error
}

// Purchase is a payment to start on Helcim's form.
type Purchase struct {
	AmountCents int64
	Description string
	// InvoiceNumber is the attempt's, which the transaction must carry.
	InvoiceNumber string
	// Language is the form's: "en" or "fr".
	Language string
	// CustomerCode, for a monthly payment, asks Helcim to keep the card
	// on a new customer with this code, for the later months.
	CustomerCode string
	// PayerName names that customer, when the payer gave a name; the
	// customer code does otherwise.
	PayerName string
}

// errNoTransaction: Helcim has no transaction by the id given.
var errNoTransaction = errors.New("payments: Helcim has no such transaction")

// errNoSubscription: Helcim has no subscription by the id given.
var errNoSubscription = errors.New("payments: Helcim has no such subscription")

// errPlanUnusable: Helcim made a payment plan Writ cannot use (not in
// Canadian dollars, say).
var errPlanUnusable = errors.New("payments: Helcim's payment plan cannot take monthly payments")

// Settings choose the provider.
type Settings struct {
	// Dir is the stand-in's folder (PAYMENTS_DIR); empty is Helcim.
	Dir string
	// TokenKey seals the workspaces' tokens and signs payment links
	// (PAYMENTS_TOKEN_KEY: 32 bytes in base64); empty takes no payments.
	TokenKey string
	// HelcimAPI replaces Helcim's address in tests; empty is Helcim's.
	HelcimAPI string
}

// Setup returns the provider and sealer the settings ask for: Helcim with
// a token key, the stand-in with a token key and a folder, and neither
// (both nil) without a token key.
func Setup(s Settings) (Provider, *Sealer, error) {
	if s.TokenKey == "" {
		if s.Dir != "" {
			return nil, nil, errors.New("PAYMENTS_DIR: needs PAYMENTS_TOKEN_KEY")
		}
		return nil, nil, nil
	}
	key, err := ParseKey(s.TokenKey)
	if err != nil {
		return nil, nil, err
	}
	sealer, err := NewSealer(key)
	if err != nil {
		return nil, nil, err
	}
	if s.Dir != "" {
		standIn, err := NewStandIn(s.Dir)
		return standIn, sealer, err
	}
	return NewHelcim(s.HelcimAPI), sealer, nil
}

// Mode names the provider for the start-up log and the admin panel.
func Mode(p Provider) string {
	switch p.(type) {
	case nil:
		return "off"
	case *StandIn:
		return "stand-in"
	default:
		return "helcim"
	}
}

// Helcim is the Provider in production.
type Helcim struct {
	client *helcim.Client
}

// NewHelcim returns Helcim at base; empty is Helcim's own API.
func NewHelcim(base string) *Helcim { return &Helcim{client: helcim.New(base)} }

// providerError maps the helcim package's errors to this package's,
// keeping the cause.
func providerError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, helcim.ErrRefused):
		return fmt.Errorf("%w: %w: %w", ErrProviderUnavailable, ErrTokenRefused, err)
	case errors.Is(err, helcim.ErrNotFound):
		return fmt.Errorf("%w: %w", errNoTransaction, err)
	}
	return fmt.Errorf("%w: %w", ErrProviderUnavailable, err)
}

// Check calls Helcim's connection test.
func (h *Helcim) Check(ctx context.Context, token string) error {
	return providerError(h.client.ConnectionTest(ctx, token))
}

// dollars writes cents as Helcim's amount, a JSON number: 25.00.
func dollars(cents int64) json.Number { return helcim.Dollars(cents) }

// StartPurchase starts a purchase with an invoice of one line, numbered
// for the attempt, so the transaction can be found by it later. For a
// monthly payment, Helcim keeps the card on a new customer as its
// default, for the subscription Writ starts once it is paid.
func (h *Helcim) StartPurchase(ctx context.Context, token string, p Purchase) (string, error) {
	amount := dollars(p.AmountCents)
	body := map[string]any{
		"paymentType": "purchase", "amount": amount, "currency": "CAD", "language": p.Language,
		"invoiceRequest": map[string]any{
			"invoiceNumber": p.InvoiceNumber,
			"lineItems": []map[string]any{{
				"description": p.Description, "quantity": 1, "price": amount, "total": amount,
			}},
		},
	}
	if p.CustomerCode != "" {
		name := p.PayerName
		if name == "" {
			name = p.CustomerCode
		}
		body["customerRequest"] = map[string]any{"customerCode": p.CustomerCode, "contactName": name}
		body["setAsDefaultPaymentMethod"] = 1
	}
	checkout, err := h.client.Initialize(ctx, token, body)
	return checkout, providerError(err)
}

// Transaction reads a card transaction.
func (h *Helcim) Transaction(ctx context.Context, token, id string) (helcim.Transaction, error) {
	t, err := h.client.Transaction(ctx, token, id)
	return t, providerError(err)
}

// TransactionsByInvoice lists an invoice's card transactions.
func (h *Helcim) TransactionsByInvoice(ctx context.Context, token, invoiceNumber string) ([]helcim.Transaction, error) {
	list, err := h.client.TransactionsByInvoice(ctx, token, invoiceNumber)
	return list, providerError(err)
}

// StandIn takes the place of Helcim in development and tests. It accepts
// any token of 16 characters or more unless it contains "refused", and
// keeps each purchase as a JSON file in its folder, so the API and the
// worker see the same ones. A purchase's checkout token is also its
// transaction id: reading the transaction pays it, as if the payer had
// filled in Helcim's form, unless a test declined it first. Monthly
// payments' plans and subscriptions are files too (provider_monthly.go).
type StandIn struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

// NewStandIn returns a stand-in keeping its purchases in dir, which it
// makes.
func NewStandIn(dir string) (*StandIn, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("payments: making PAYMENTS_DIR: %w", err)
	}
	return &StandIn{dir: dir, now: time.Now}, nil
}

type standInPurchase struct {
	AmountCents   int64     `json:"amount_cents"`
	Description   string    `json:"description"`
	InvoiceNumber string    `json:"invoice_number"`
	Language      string    `json:"language"`
	CustomerCode  string    `json:"customer_code,omitempty"`
	Created       time.Time `json:"created"`
	Paid          bool      `json:"paid"`
	Declined      bool      `json:"declined"`
}

func (s *StandIn) path(id string) string {
	return filepath.Join(s.dir, "purchase-"+id+".json")
}

func (s *StandIn) read(id string) (standInPurchase, error) {
	var p standInPurchase
	if !helcim.IDShape.MatchString(id) {
		return p, errNoTransaction
	}
	data, err := os.ReadFile(s.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return p, errNoTransaction
	}
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(data, &p)
}

func (s *StandIn) write(id string, p standInPurchase) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path(id), data, 0o600)
}

// Check refuses a short token, or one containing "refused".
func (s *StandIn) Check(_ context.Context, token string) error {
	if len(token) < 16 || strings.Contains(token, "refused") {
		return fmt.Errorf("%w: %w: the stand-in refuses this token", ErrProviderUnavailable, ErrTokenRefused)
	}
	return nil
}

// StartPurchase keeps the purchase and returns its id, twelve digits.
func (s *StandIn) StartPurchase(ctx context.Context, token string, p Purchase) (string, error) {
	if err := s.Check(ctx, token); err != nil {
		return "", err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(900_000_000_000))
	if err != nil {
		return "", err
	}
	id := fmt.Sprintf("%d", 100_000_000_000+n.Int64())
	s.mu.Lock()
	defer s.mu.Unlock()
	return id, s.write(id, standInPurchase{
		AmountCents: p.AmountCents, Description: p.Description, InvoiceNumber: p.InvoiceNumber, Language: p.Language,
		CustomerCode: p.CustomerCode, Created: s.now(),
	})
}

func (p standInPurchase) transaction(id string) helcim.Transaction {
	status := "APPROVED"
	if p.Declined {
		status = "DECLINED"
	}
	return helcim.Transaction{
		ID: id, Status: status, Type: "purchase", Amount: string(dollars(p.AmountCents)), Currency: "CAD",
		CardType: "VI", CardNumber: "4111111111", CardHolderName: "Test Payer", InvoiceNumber: p.InvoiceNumber,
		CustomerCode: p.CustomerCode, Created: p.Created.In(helcim.Zone).Truncate(time.Second),
	}
}

// Transaction pays the purchase, unless it was declined, and returns it.
func (s *StandIn) Transaction(_ context.Context, _, id string) (helcim.Transaction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.read(id)
	if err != nil {
		return helcim.Transaction{}, err
	}
	if !p.Declined && !p.Paid {
		p.Paid = true
		if err := s.write(id, p); err != nil {
			return helcim.Transaction{}, err
		}
	}
	return p.transaction(id), nil
}

// TransactionsByInvoice returns the paid or declined purchases with the
// invoice number.
func (s *StandIn) TransactionsByInvoice(_ context.Context, _, invoiceNumber string) ([]helcim.Transaction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := filepath.Glob(filepath.Join(s.dir, "purchase-*.json"))
	if err != nil {
		return nil, err
	}
	var out []helcim.Transaction
	for _, name := range names {
		id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(name), "purchase-"), ".json")
		p, err := s.read(id)
		if err != nil {
			return nil, err
		}
		if p.InvoiceNumber == invoiceNumber && (p.Paid || p.Declined) {
			out = append(out, p.transaction(id))
		}
	}
	return out, nil
}

// SetPaid pays a purchase, as if the payer filled in the form and closed
// the page before Writ heard: for tests.
func (s *StandIn) SetPaid(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.read(id)
	if err != nil {
		return err
	}
	p.Paid = true
	return s.write(id, p)
}

// Decline declines a purchase: for tests.
func (s *StandIn) Decline(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.read(id)
	if err != nil {
		return err
	}
	p.Declined = true
	return s.write(id, p)
}
