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

	"github.com/Writ-HQ/writ/api/internal/stripehook"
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
	// CheckPrices checks the plans' prices, at start-up: each must exist,
	// be in Canadian dollars and recur every month or every year as its
	// plan says. A price that is wrong is ErrPriceMismatch; Stripe not
	// answering is ErrProviderUnavailable.
	CheckPrices(ctx context.Context, prices Prices) error
}

// ErrPriceMismatch is a price in BILLING_PRICES that Writ cannot charge
// for its plan.
var ErrPriceMismatch = errors.New("billing: a price in BILLING_PRICES does not suit its plan")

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
// stand-in with a folder, or nil for neither. The configuration
// (config.loadBilling) refuses both.
func Setup(s Settings) (Provider, error) {
	switch {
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
// go straight back to the web app. With Deliver set, a checkout also
// sends the billing webhook the event Stripe would, starting the
// subscription; otherwise (in tests) subscriptions start, change and end
// only by sending its webhook events, signed with the webhook secret
// (stripehook.Sign).
type StandIn struct {
	dir string
	// Deliver, if set, receives the events a checkout makes, signed with
	// Secret: the billing service's Receive.
	Deliver func(ctx context.Context, body []byte, signature string) error
	// Secret is the billing webhook's (BILLING_WEBHOOK_SECRET).
	Secret string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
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
// success page, as Stripe would after paying. With Deliver set, it sends
// the subscription's start first.
func (s *StandIn) CreateCheckout(ctx context.Context, c Checkout) (string, error) {
	id := standInID("cs_")
	if err := s.write(id, map[string]any{
		"customer": c.CustomerID, "tenant_id": c.TenantID, "price": c.PriceID, "language": c.Language, "trial_end": c.TrialEnd,
	}); err != nil {
		return "", err
	}
	if s.Deliver != nil {
		if err := s.deliverStart(ctx, c); err != nil {
			return "", err
		}
	}
	return strings.ReplaceAll(c.SuccessURL, "{CHECKOUT_SESSION_ID}", id), nil
}

// deliverStart sends customer.subscription.created for the checkout, as
// Stripe would once it is paid: trialing until the trial's end if there
// is one, else active for a month.
func (s *StandIn) deliverStart(ctx context.Context, c Checkout) error {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	status, periodEnd := "active", now.AddDate(0, 1, 0)
	if c.TrialEnd != nil {
		status, periodEnd = "trialing", *c.TrialEnd
	}
	body, err := json.Marshal(map[string]any{
		"id": standInID("evt_"), "object": "event", "type": "customer.subscription.created", "created": now.Unix(),
		"data": map[string]any{"object": map[string]any{
			"id": standInID("sub_"), "object": "subscription", "customer": c.CustomerID, "status": status,
			"cancel_at_period_end": false,
			"items": map[string]any{"data": []any{map[string]any{
				"price": map[string]any{"id": c.PriceID}, "current_period_end": periodEnd.Unix(),
			}}},
		}},
	})
	if err != nil {
		return err
	}
	return s.Deliver(ctx, body, stripehook.Sign(body, s.Secret, now))
}

// PortalLink returns the return link: the stand-in has no portal.
func (s *StandIn) PortalLink(_ context.Context, _, returnURL, _ string) (string, error) {
	return returnURL, nil
}

// CheckPrices takes any prices: the stand-in has none of its own.
func (s *StandIn) CheckPrices(context.Context, Prices) error { return nil }
