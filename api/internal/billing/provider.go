package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Provider is what Writ asks of Helcim, on Writ's own Helcim account
// (decision 0087). Helcim tells Writ nothing on its own but a card
// transaction's id, so Writ reads subscriptions back (SyncWorker). It is
// apart from the payments module's Provider, which works on the
// workspaces' own accounts (decision 0057).
type Provider interface {
	// CreateCustomer makes the workspace's customer and returns its code.
	CreateCustomer(ctx context.Context, c Customer) (string, error)
	// StartCheck starts a card check on Helcim's form (a HelcimPay.js
	// verify, no charge) for the customer, which saves the card as the
	// customer's default, and returns Helcim's checkout token.
	StartCheck(ctx context.Context, customerCode, language string) (string, error)
	// Transaction reads a card transaction back: ErrNotFound if Helcim
	// has none with that id.
	Transaction(ctx context.Context, id string) (Transaction, error)
	// Plan reads a payment plan: ErrNotFound if there is none.
	Plan(ctx context.Context, id string) (PaymentPlan, error)
	// Subscribe starts a subscription that charges the customer's default
	// card. key is Helcim's idempotency key (idempotencyKey).
	Subscribe(ctx context.Context, s NewSubscription, key string) (ProviderSubscription, error)
	// Cancel cancels a subscription: Helcim charges nothing more.
	Cancel(ctx context.Context, subscriptionID string) error
	// Subscriptions lists the customer's subscriptions; for customerCode
	// "", every subscription on the account.
	Subscriptions(ctx context.Context, customerCode string) ([]ProviderSubscription, error)
	// LatestPayment returns the subscription's latest payment Helcim has
	// tried, if any.
	LatestPayment(ctx context.Context, subscriptionID string) (Payment, bool, error)
	// RetryPayment asks Helcim to try a declined payment again. key is
	// Helcim's idempotency key.
	RetryPayment(ctx context.Context, subscriptionID string, paymentNumber int, key string) error
}

// Errors from a provider.
var (
	// ErrNotFound: Helcim has no such thing.
	ErrNotFound = errors.New("billing: Helcim has no such record")
	// ErrPlanMismatch is a plan in BILLING_PLANS that Writ cannot sell as
	// its plan.
	ErrPlanMismatch = errors.New("billing: a plan in BILLING_PLANS does not suit its plan")
)

// Customer is a workspace's customer to make. Name is the workspace's:
// nothing about a person is sent.
type Customer struct {
	TenantID uuid.UUID
	Name     string
}

// Transaction is the part of a card transaction Writ checks.
type Transaction struct {
	ID           string
	Status       string
	Type         string
	CustomerCode string
	// CardType is Helcim's brand code (VI, MC, ...).
	CardType string
	// CardNumber is the first six and last four digits.
	CardNumber string
	Created    time.Time
}

// approvedCheck reports whether the transaction is an approved card
// check. Helcim's documentation spells approval both ways.
func (t Transaction) approvedCheck() bool {
	status := strings.ToUpper(t.Status)
	return (status == "APPROVED" || status == "APPROVAL") && strings.EqualFold(t.Type, "verify")
}

// card returns the brand and last four digits to keep, if the
// transaction has them in the shapes the database takes.
func (t Transaction) card() (brand, last4 *string) {
	if b := strings.TrimSpace(t.CardType); cardBrandShape.MatchString(b) {
		brand = &b
	}
	if n := strings.TrimSpace(t.CardNumber); len(n) >= 4 && last4Shape.MatchString(n[len(n)-4:]) {
		l := n[len(n)-4:]
		last4 = &l
	}
	return brand, last4
}

// PaymentPlan is the part of a Helcim payment plan Writ checks.
type PaymentPlan struct {
	ID              string
	Type            string
	Status          string
	Currency        string
	BillingPeriod   string
	Increments      int
	PaymentMethod   string
	RecurringAmount json.Number
}

// NewSubscription is a subscription to start.
type NewSubscription struct {
	PlanID       string
	CustomerCode string
	// Start is the day of the first charge, in Helcim's time zone.
	Start  time.Time
	Amount json.Number
}

// ProviderSubscription is a subscription as Helcim says it is.
type ProviderSubscription struct {
	ID           string
	CustomerCode string
	PlanID       string
	// Status is Helcim's: active, paused, cancelled, term_ending or
	// term_ended.
	Status string
	// NextBilling is noon, in Helcim's time zone, on the next billing
	// date; nil if Helcim gives none.
	NextBilling *time.Time
	// FailedPayments is Helcim's hasFailedPayments, which may stay set
	// once a payment is retried; LatestPayment says.
	FailedPayments bool
}

// Payment is a subscription's payment.
type Payment struct {
	Number int
	// Status is Helcim's: approved, declined, failed or waiting.
	Status string
}

// failed reports whether the payment did not go through.
func (p Payment) failed() bool {
	return p.Status == "declined" || p.Status == "failed"
}

// helcimZone is Helcim's own time zone: its dates are Mountain time.
var helcimZone = mustLoad("America/Edmonton")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// dayOf is the start of t's day in Helcim's time zone.
func dayOf(t time.Time) time.Time {
	y, m, d := t.In(helcimZone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, helcimZone)
}

// parseDay reads Helcim's YYYY-MM-DD as noon that day in its time zone,
// which falls on the same date across Canada; nil for an empty date.
func parseDay(s string) *time.Time {
	d, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(s), helcimZone)
	if err != nil || d.Year() < 2000 {
		return nil
	}
	noon := d.Add(12 * time.Hour)
	return &noon
}

// parseTime reads Helcim's "YYYY-MM-DD HH:MM:SS", Mountain time.
func parseTime(s string) (time.Time, bool) {
	t, err := time.ParseInLocation(time.DateTime, strings.TrimSpace(s), helcimZone)
	if err != nil || t.Year() < 2000 {
		return time.Time{}, false
	}
	return t, true
}

// idempotencyKey is Helcim's Recurring API key for a request made once
// for id: exactly 25 letters and digits.
func idempotencyKey(id uuid.UUID) string {
	return strings.ReplaceAll(id.String(), "-", "")[:25]
}

// Settings choose the provider.
type Settings struct {
	// Token is Writ's Helcim API token (BILLING_HELCIM_TOKEN).
	Token string
	// Dir is the stand-in's folder (BILLING_DIR).
	Dir string
}

// Setup returns the provider the settings ask for: Helcim with a token,
// the stand-in with a folder, or nil for neither. The configuration
// (config.loadBilling) refuses both.
func Setup(s Settings) (Provider, error) {
	switch {
	case s.Token != "":
		return NewHelcim(s.Token, ""), nil
	case s.Dir != "":
		return NewStandIn(s.Dir)
	}
	return nil, nil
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

// CheckPlans checks the plans at start-up: each must exist, be active, in
// Canadian dollars, a subscription plan (billed from each subscription's
// own start), charge cards, and bill every month or every year as its
// name says. A plan that is wrong is ErrPlanMismatch; Helcim not
// answering is ErrProviderUnavailable. The stand-in takes any plans.
func CheckPlans(ctx context.Context, p Provider, plans Plans) error {
	if _, ok := p.(*StandIn); ok || p == nil {
		return nil
	}
	for _, plan := range plans.Plans() {
		pp, err := p.Plan(ctx, plans[plan])
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: %s is not a payment plan in Helcim", ErrPlanMismatch, plan)
		}
		if err != nil {
			return err
		}
		period := "monthly"
		if plan == Yearly {
			period = "yearly"
		}
		amount, err := pp.RecurringAmount.Float64()
		switch {
		case pp.Status != "active":
			return fmt.Errorf("%w: %s is not active", ErrPlanMismatch, plan)
		case pp.Currency != "CAD":
			return fmt.Errorf("%w: %s is not in CAD", ErrPlanMismatch, plan)
		case pp.Type != "subscription":
			return fmt.Errorf("%w: %s is not a subscription plan", ErrPlanMismatch, plan)
		case pp.BillingPeriod != period || pp.Increments > 1:
			return fmt.Errorf("%w: %s does not bill %s", ErrPlanMismatch, plan, period)
		case pp.PaymentMethod != "card" && pp.PaymentMethod != "card_bank":
			return fmt.Errorf("%w: %s does not take cards", ErrPlanMismatch, plan)
		case err != nil || amount <= 0:
			return fmt.Errorf("%w: %s has no recurring amount", ErrPlanMismatch, plan)
		}
	}
	return nil
}
