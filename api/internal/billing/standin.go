package billing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// StandIn takes the place of Helcim in development and tests (decision
// 0087). It keeps customers, card checks and subscriptions as JSON files
// in a folder, which the API and the worker share. A card check's token
// is also its transaction id: the web app finishes a stand-in check with
// the token, as Helcim's form would give a transaction id. Tests change a
// subscription as Helcim would with SetSubscription.
type StandIn struct {
	dir string
	mu  sync.Mutex
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// NewStandIn returns a stand-in keeping its files in dir, which it makes.
func NewStandIn(dir string) (*StandIn, error) {
	for _, sub := range []string{"customers", "checks", "subscriptions"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
			return nil, fmt.Errorf("billing: making BILLING_DIR: %w", err)
		}
	}
	return &StandIn{dir: dir}, nil
}

func (s *StandIn) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *StandIn) path(kind, id string) string {
	return filepath.Join(s.dir, kind, id+".json")
}

func (s *StandIn) write(kind, id string, what any) error {
	data, err := json.MarshalIndent(what, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path(kind, id), data, 0o600)
}

func (s *StandIn) read(kind, id string, into any) error {
	data, err := os.ReadFile(s.path(kind, id))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

type standInCheck struct {
	CustomerCode string    `json:"customer_code"`
	Created      time.Time `json:"created"`
}

type standInSubscription struct {
	ProviderSubscription
	Payment *Payment `json:"payment,omitempty"`
}

// CreateCustomer makes a customer. It keeps no name.
func (s *StandIn) CreateCustomer(_ context.Context, c Customer) (string, error) {
	code := "STANDIN" + randomHex(6)
	return code, s.write("customers", code, map[string]any{"tenant_id": c.TenantID})
}

// StartCheck makes a card check for the customer; its token is the
// transaction id that finishes it.
func (s *StandIn) StartCheck(_ context.Context, customerCode, _ string) (string, error) {
	if !customerCodeShape.MatchString(customerCode) {
		return "", ErrNotFound
	}
	token := "standin-" + randomHex(10)
	return token, s.write("checks", token, standInCheck{CustomerCode: customerCode, Created: s.now()})
}

// Transaction answers for a card check it started: approved, with the
// test card Helcim's documentation gives.
func (s *StandIn) Transaction(_ context.Context, id string) (Transaction, error) {
	if !transactionShape.MatchString(id) {
		return Transaction{}, ErrNotFound
	}
	var c standInCheck
	if err := s.read("checks", id, &c); err != nil {
		return Transaction{}, err
	}
	return Transaction{
		ID: id, Status: "APPROVED", Type: "verify", CustomerCode: c.CustomerCode,
		CardType: "VI", CardNumber: "4124939990", Created: c.Created,
	}, nil
}

// Plan answers for any plan: the stand-in has none of its own.
func (s *StandIn) Plan(_ context.Context, id string) (PaymentPlan, error) {
	return PaymentPlan{
		ID: id, Type: "subscription", Status: "active", Currency: "CAD", PaymentMethod: "card", RecurringAmount: "10.00",
	}, nil
}

func standInID() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(900_000_000))
	return fmt.Sprint(100_000_000 + n.Int64())
}

// Subscribe starts an active subscription whose next billing is its
// start, or a month on if that is today or before.
func (s *StandIn) Subscribe(_ context.Context, n NewSubscription, _ string) (ProviderSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := dayOf(n.Start).Add(12 * time.Hour)
	if !dayOf(n.Start).After(dayOf(s.now())) {
		next = next.AddDate(0, 1, 0)
	}
	sub := ProviderSubscription{ID: standInID(), CustomerCode: n.CustomerCode, PlanID: n.PlanID, Status: "active", NextBilling: &next}
	return sub, s.write("subscriptions", sub.ID, standInSubscription{ProviderSubscription: sub})
}

// Cancel cancels a subscription.
func (s *StandIn) Cancel(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sub standInSubscription
	if err := s.read("subscriptions", id, &sub); err != nil {
		return err
	}
	sub.Status = "cancelled"
	return s.write("subscriptions", id, sub)
}

// Subscriptions lists the customer's subscriptions, or all of them.
func (s *StandIn) Subscriptions(_ context.Context, customerCode string) ([]ProviderSubscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := filepath.Glob(filepath.Join(s.dir, "subscriptions", "*.json"))
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []ProviderSubscription
	for _, name := range names {
		var sub standInSubscription
		data, err := os.ReadFile(name) //nolint:gosec // a file the stand-in wrote, in its own folder
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &sub); err != nil {
			return nil, err
		}
		if customerCode == "" || sub.CustomerCode == customerCode {
			out = append(out, sub.ProviderSubscription)
		}
	}
	return out, nil
}

// LatestPayment returns the payment SetSubscription set, if any.
func (s *StandIn) LatestPayment(_ context.Context, id string) (Payment, bool, error) {
	var sub standInSubscription
	if err := s.read("subscriptions", id, &sub); err != nil {
		return Payment{}, false, err
	}
	if sub.Payment == nil {
		return Payment{}, false, nil
	}
	return *sub.Payment, true, nil
}

// RetryPayment approves the latest payment.
func (s *StandIn) RetryPayment(_ context.Context, id string, number int, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sub standInSubscription
	if err := s.read("subscriptions", id, &sub); err != nil {
		return err
	}
	if sub.Payment == nil || sub.Payment.Number != number || !sub.Payment.failed() {
		return fmt.Errorf("%w: no declined payment %d", ErrProviderUnavailable, number)
	}
	sub.Payment.Status, sub.FailedPayments = "approved", false
	return s.write("subscriptions", id, sub)
}

// SetSubscription changes a subscription as Helcim would: its status,
// and its latest payment's (empty for none).
func (s *StandIn) SetSubscription(id, status, paymentStatus string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sub standInSubscription
	if err := s.read("subscriptions", id, &sub); err != nil {
		return err
	}
	sub.Status = status
	sub.Payment, sub.FailedPayments = nil, false
	if paymentStatus != "" {
		sub.Payment = &Payment{Number: 1, Status: paymentStatus}
		sub.FailedPayments = sub.Payment.failed()
	}
	return s.write("subscriptions", id, sub)
}
