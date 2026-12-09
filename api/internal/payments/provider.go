package payments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Provider is what Writ asks of Stripe. Everything else Stripe tells Writ
// through its webhook.
type Provider interface {
	// CreateAccount makes a connected account for a workspace: the full
	// Stripe Dashboard, Stripe liable for losses, the account paying its
	// own fees. It returns the account's id.
	CreateAccount(ctx context.Context, email string) (string, error)
	// OnboardingLink returns a single-use link to Stripe's pages, where
	// the owner gives Stripe what it needs.
	OnboardingLink(ctx context.Context, accountID, refreshURL, returnURL string) (string, error)
	// Account reads whether the account can take payments.
	Account(ctx context.Context, accountID string) (AccountState, error)
	// CreateCheckout makes a payment link on the account, as a direct
	// charge: the money is the account's.
	CreateCheckout(ctx context.Context, accountID string, c Checkout) (CheckoutSession, error)
}

// AccountState is what Stripe says of an account.
type AccountState struct {
	DetailsSubmitted bool
	ChargesEnabled   bool
}

// Checkout is a payment link to make.
type Checkout struct {
	PaymentID   uuid.UUID
	Kind        Kind
	AmountCents int64
	Description string
	// Email is filled in on Stripe's page; empty asks the payer.
	Email      string
	Language   string
	SuccessURL string
	CancelURL  string
	ExpiresAt  time.Time
}

// CheckoutSession is the link made.
type CheckoutSession struct {
	ID  string
	URL string
}

// Settings choose the provider.
type Settings struct {
	// SecretKey is Stripe's (STRIPE_SECRET_KEY).
	SecretKey string
	// Dir is the stand-in's folder (PAYMENTS_DIR).
	Dir string
}

// Setup returns the provider the settings ask for: Stripe with a secret
// key, the stand-in with a folder, or nil for neither. Both is an error.
func Setup(s Settings) (Provider, error) {
	switch {
	case s.SecretKey != "" && s.Dir != "":
		return nil, errors.New("payments: STRIPE_SECRET_KEY and PAYMENTS_DIR: set one, not both")
	case s.SecretKey != "":
		return NewStripe(s.SecretKey, ""), nil
	case s.Dir != "":
		return NewStandIn(s.Dir)
	}
	return nil, nil
}

// StandIn takes the place of Stripe in development and tests. It writes
// what it is asked to a folder, one JSON file each; its accounts can take
// payments at once, and its links go straight to where a paid link would.
// Payments are completed by sending its webhook events, signed with the
// webhook secret (tests and `make` do).
type StandIn struct {
	dir string
	mu  sync.Mutex
	// Accounts it made, and whether each can take payments: tests set
	// one false to see an account still being set up.
	ready map[string]bool
}

// NewStandIn returns a stand-in writing to dir, which it makes.
func NewStandIn(dir string) (*StandIn, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("payments: making PAYMENTS_DIR: %w", err)
	}
	return &StandIn{dir: dir, ready: map[string]bool{}}, nil
}

// SetReady sets whether an account the stand-in made can take payments.
func (s *StandIn) SetReady(accountID string, ready bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready[accountID] = ready
}

func standInID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + "standin" + hex.EncodeToString(b[:])
}

func (s *StandIn) write(id string, what any) error {
	data, err := json.MarshalIndent(what, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, id+".json"), data, 0o600)
}

// CreateAccount makes an account that can take payments.
func (s *StandIn) CreateAccount(_ context.Context, _ string) (string, error) {
	id := standInID("acct_")
	s.SetReady(id, true)
	return id, s.write(id, map[string]any{"account": id})
}

// OnboardingLink returns the return link: there is nothing to fill in.
func (s *StandIn) OnboardingLink(_ context.Context, _, _, returnURL string) (string, error) {
	return returnURL, nil
}

// Account says whether the account can take payments.
func (s *StandIn) Account(_ context.Context, accountID string) (AccountState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ready, ok := s.ready[accountID]
	if !ok {
		// Made before this process started: a stand-in account is ready.
		ready = strings.HasPrefix(accountID, "acct_standin")
	}
	return AccountState{DetailsSubmitted: ready, ChargesEnabled: ready}, nil
}

// CreateCheckout writes the link asked for, and returns the success page
// with the session's id, as Stripe would after paying.
func (s *StandIn) CreateCheckout(_ context.Context, accountID string, c Checkout) (CheckoutSession, error) {
	id := standInID("cs_")
	if err := s.write(id, map[string]any{
		"account": accountID, "payment_id": c.PaymentID, "kind": c.Kind, "amount_cents": c.AmountCents,
		"description": c.Description, "language": c.Language, "expires_at": c.ExpiresAt,
	}); err != nil {
		return CheckoutSession{}, err
	}
	link := strings.ReplaceAll(c.SuccessURL, "{CHECKOUT_SESSION_ID}", url.QueryEscape(id))
	return CheckoutSession{ID: id, URL: link}, nil
}
