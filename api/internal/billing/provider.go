package billing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Provider is what Writ asks of Stripe Billing, on Writ's own Stripe
// account. Everything else Stripe tells Writ through the billing webhook.
// It is apart from the payments module's Provider, which works on the
// workspaces' own accounts (decision 0057).
type Provider interface {
	// CreateCustomer makes the workspace's customer and returns its id.
	CreateCustomer(ctx context.Context, c Customer) (string, error)
	// CreateCheckout makes a Checkout Session that subscribes the
	// customer to a price, and returns its link.
	CreateCheckout(ctx context.Context, c Checkout) (string, error)
	// PortalLink returns a link to Stripe's customer portal.
	PortalLink(ctx context.Context, customerID, returnURL, language string) (string, error)
}

// Customer is a workspace's customer to make. Email is the subscribing
// owner's verified address, for Stripe's receipts; empty leaves it to
// Checkout. Name is the workspace's.
type Customer struct {
	TenantID uuid.UUID
	Name     string
	Email    string
	Language string
}

// Checkout is a subscription to start.
type Checkout struct {
	TenantID   uuid.UUID
	CustomerID string
	PriceID    string
	Language   string
	SuccessURL string
	CancelURL  string
	// TrialEnd, if set, is when Stripe makes the first charge: the end of
	// the workspace's own trial.
	TrialEnd *time.Time
}

// Settings choose the provider.
type Settings struct {
	// Key is Stripe's (BILLING_STRIPE_KEY).
	Key string
	// Dir is the stand-in's folder (BILLING_DIR).
	Dir string
}

// Setup returns the provider the settings ask for: Stripe with a key, the
// stand-in with a folder, or nil for neither. Both is an error.
func Setup(s Settings) (Provider, error) {
	switch {
	case s.Key != "" && s.Dir != "":
		return nil, errors.New("billing: BILLING_STRIPE_KEY and BILLING_DIR: set one, not both")
	case s.Key != "":
		return NewStripe(s.Key, ""), nil
	case s.Dir != "":
		return NewStandIn(s.Dir)
	}
	return nil, nil
}

// Mode names the provider for the start-up log.
func Mode(p Provider) string {
	switch p.(type) {
	case nil:
		return "off"
	case *StandIn:
		return "stand-in"
	default:
		return "stripe"
	}
}

// StandIn takes the place of Stripe Billing in development and tests. It
// writes what it is asked to a folder, one JSON file each, and its links
// go straight back to the web app. Subscriptions start, change and end by
// sending its webhook events, signed with the webhook secret
// (payments.Sign), as tests do.
type StandIn struct {
	dir string
}

// NewStandIn returns a stand-in writing to dir, which it makes.
func NewStandIn(dir string) (*StandIn, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("billing: making BILLING_DIR: %w", err)
	}
	return &StandIn{dir: dir}, nil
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

// CreateCustomer makes a customer. It keeps no name or address.
func (s *StandIn) CreateCustomer(_ context.Context, c Customer) (string, error) {
	id := standInID("cus_")
	return id, s.write(id, map[string]any{"customer": id, "tenant_id": c.TenantID, "language": c.Language})
}

// CreateCheckout writes the subscription asked for and returns the
// success page, as Stripe would after paying.
func (s *StandIn) CreateCheckout(_ context.Context, c Checkout) (string, error) {
	id := standInID("cs_")
	if err := s.write(id, map[string]any{
		"customer": c.CustomerID, "tenant_id": c.TenantID, "price": c.PriceID, "language": c.Language, "trial_end": c.TrialEnd,
	}); err != nil {
		return "", err
	}
	return strings.ReplaceAll(c.SuccessURL, "{CHECKOUT_SESSION_ID}", id), nil
}

// PortalLink returns the return link: the stand-in has no portal.
func (s *StandIn) PortalLink(_ context.Context, _, returnURL, _ string) (string, error) {
	return returnURL, nil
}
