// Package billing is how a workspace pays for Writ (decision 0065): Stripe
// Billing on Writ's own Stripe account, one plan per workspace, monthly or
// yearly. Owners subscribe through Stripe Checkout and manage the
// subscription in Stripe's customer portal; Stripe's events, through the
// billing webhook, set the workspace's billing status (tenants.Billing).
//
// It owns billing_customers, billing_subscriptions and billing_events.
// It is apart from the payments module, through which workspaces take
// money from their own people on their own Stripe accounts.
package billing

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Plan is how often a workspace pays.
type Plan string

// The plans. Their prices are Stripe's, named in BILLING_PRICES.
const (
	Monthly Plan = "monthly"
	Yearly  Plan = "yearly"
)

// Prices are the Stripe prices of the plans this server offers.
type Prices map[Plan]string

var priceShape = regexp.MustCompile(`^price_[A-Za-z0-9_]{1,250}$`)

// ParsePrices reads BILLING_PRICES: plan=price id, comma-separated, for
// monthly, yearly or both, each once. Empty is no prices.
func ParsePrices(v string) (Prices, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	out := Prices{}
	for part := range strings.SplitSeq(v, ",") {
		plan, price, _ := strings.Cut(strings.TrimSpace(part), "=")
		p := Plan(strings.TrimSpace(plan))
		price = strings.TrimSpace(price)
		if (p != Monthly && p != Yearly) || !priceShape.MatchString(price) || out[p] != "" {
			return nil, errors.New("BILLING_PRICES: must be monthly=price_…, yearly=price_… or both, each once")
		}
		out[p] = price
	}
	return out, nil
}

// planOf returns the plan with price, if one has it.
func (p Prices) planOf(price string) (Plan, bool) {
	for plan, id := range p {
		if id == price {
			return plan, true
		}
	}
	return "", false
}

// Plans lists the plans offered, monthly first.
func (p Prices) Plans() []Plan {
	out := make([]Plan, 0, len(p))
	for _, plan := range []Plan{Monthly, Yearly} {
		if p[plan] != "" {
			out = append(out, plan)
		}
	}
	return out
}

// SubscriptionStatus is Writ's reading of a subscription's status in
// Stripe (statusOf).
type SubscriptionStatus string

// The subscription statuses.
const (
	// SubscriptionPending is not paid yet; it changes nothing.
	SubscriptionPending SubscriptionStatus = "pending"
	// SubscriptionActive is paid, or in the trial Stripe holds before
	// the first charge.
	SubscriptionActive SubscriptionStatus = "active"
	// SubscriptionPastDue has a payment Stripe is still trying.
	SubscriptionPastDue SubscriptionStatus = "past_due"
	// SubscriptionEnded is over.
	SubscriptionEnded SubscriptionStatus = "ended"
)

// live reports whether the subscription is one the workspace pays, or
// owes, for.
func (s SubscriptionStatus) live() bool {
	return s == SubscriptionActive || s == SubscriptionPastDue
}

// stripePaused is Stripe's status for a subscription that is paused: Writ
// reads it as ended, as nothing is paid, but Stripe can resume it.
const stripePaused = "paused"

// holdsPlace reports whether a subscription keeps a second from being
// started: one that is live, or paused, which Stripe can resume.
func holdsPlace(r billingdb.BillingSubscription) bool {
	return SubscriptionStatus(r.Status).live() || r.ProviderStatus == stripePaused
}

// Subscription is a workspace's subscription as Stripe last said.
type Subscription struct {
	Status SubscriptionStatus
	// Plan is nil for a price this server no longer offers.
	Plan              *Plan
	CurrentPeriodEnd  *time.Time
	CancelAtPeriodEnd bool
}

// Account is a workspace's billing as the owner sees it.
type Account struct {
	Billing tenants.Billing
	// Subscription is the latest, or nil before the first.
	Subscription *Subscription
	Plans        []Plan
	// Customer is whether the workspace has a customer in Stripe.
	Customer bool
	// CanSubscribe is whether an owner can start a subscription now (as
	// Checkout would let them): plans are on offer, the workspace is not
	// comped, and no subscription holds its place (holdsPlace).
	CanSubscribe bool
}

// Errors.
var (
	ErrForbidden = errors.New("billing: not allowed")
	// ErrOff: this server takes no payments for Writ.
	ErrOff = errors.New("billing: Stripe Billing is not set up on this server")
	// ErrProviderUnavailable: Stripe could not be reached, or refused.
	ErrProviderUnavailable = errors.New("billing: Stripe is not answering")
	// ErrAlreadySubscribed: the workspace has a live or paused
	// subscription.
	ErrAlreadySubscribed = errors.New("billing: the workspace is already subscribed")
	// ErrNotNeeded: the workspace is comped.
	ErrNotNeeded = errors.New("billing: the workspace is comped")
	// ErrNoCustomer: the workspace has never subscribed.
	ErrNoCustomer = errors.New("billing: the workspace has no customer in Stripe")
	// ErrWebhookOff: this server takes no billing webhooks from Stripe.
	ErrWebhookOff = errors.New("billing: Stripe's billing webhook is not set up on this server")
	// ErrBadSignature: a webhook not signed with the endpoint's secret,
	// or too old.
	ErrBadSignature = errors.New("billing: the webhook is not from Stripe")
	// ErrBadWebhook: a signed body that is not an event.
	ErrBadWebhook = errors.New("billing: the webhook is not an event")
)

// InvalidError is input that breaks a rule, naming the field.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return "billing: " + e.Message }

// Options are the module's settings.
type Options struct {
	// Provider is Stripe or the stand-in; nil takes no payments for Writ.
	Provider Provider
	// Prices are the plans' Stripe prices.
	Prices Prices
	// WebhookSecret checks Stripe's billing webhook; empty takes none.
	WebhookSecret string
	// WebURL is the web app's address, where Stripe sends owners back.
	WebURL string
}

// Service is the billing module.
type Service struct {
	db       database.Beginner
	inserter jobs.Inserter
	opts     Options
	now      func() time.Time
}

// NewService returns a Service.
func NewService(db database.Beginner, inserter jobs.Inserter, opts Options) *Service {
	opts.WebURL = strings.TrimRight(opts.WebURL, "/")
	return &Service{db: db, inserter: inserter, opts: opts, now: time.Now}
}

func allowed(m tenants.Membership) error {
	if !m.Role.Can(tenants.BillingManage) {
		return ErrForbidden
	}
	return nil
}

func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("billing: %s: %w", what, err)
}

// plans is what this server offers: nothing without a provider.
func (s *Service) plans() []Plan {
	if s.opts.Provider == nil {
		return []Plan{}
	}
	return s.opts.Prices.Plans()
}

func toSubscription(r billingdb.BillingSubscription) *Subscription {
	out := &Subscription{
		Status: SubscriptionStatus(r.Status), CurrentPeriodEnd: r.CurrentPeriodEnd, CancelAtPeriodEnd: r.CancelAtPeriodEnd,
	}
	if r.Plan != nil {
		p := Plan(*r.Plan)
		out.Plan = &p
	}
	return out
}

// customerOf returns the tenant's customer, or nil.
func customerOf(ctx context.Context, q *billingdb.Queries) (*billingdb.BillingCustomer, error) {
	c, err := q.GetCustomer(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Get returns the workspace's billing.
func (s *Service) Get(ctx context.Context, user auth.User, m tenants.Membership) (Account, error) {
	if err := allowed(m); err != nil {
		return Account{}, err
	}
	out := Account{Plans: s.plans()}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		if out.Billing, err = tenants.BillingOf(ctx, tx); err != nil {
			return err
		}
		q := billingdb.New(tx)
		c, err := customerOf(ctx, q)
		if err != nil {
			return err
		}
		out.Customer = c != nil
		subs, err := q.ListSubscriptions(ctx)
		if err != nil {
			return err
		}
		if len(subs) > 0 {
			out.Subscription = toSubscription(subs[0])
		}
		out.CanSubscribe = len(out.Plans) > 0 && out.Billing.Status != tenants.BillingComped && !slices.ContainsFunc(subs, holdsPlace)
		return nil
	})
	return out, wrap("reading billing", err)
}

// returnURL is the web app's billing settings, where Stripe sends the
// owner back.
func (s *Service) returnURL(language, step string) string {
	return s.opts.WebURL + "/" + language + "/app/settings/billing?stripe=" + step
}

func checkLanguage(language string) error {
	if language != "en" && language != "fr" {
		return &InvalidError{Field: "locale", Message: "locale must be en or fr"}
	}
	return nil
}

// minTrialLeft is the least of a trial left for Stripe to hold the first
// charge until it ends: Stripe takes a trial_end at least two days ahead.
const minTrialLeft = 48 * time.Hour

// Checkout returns a link to Stripe Checkout that subscribes the workspace
// to the plan. The first time, it makes the workspace's customer.
func (s *Service) Checkout(ctx context.Context, user auth.User, m tenants.Membership, plan Plan, language string) (string, error) {
	if err := allowed(m); err != nil {
		return "", err
	}
	if s.opts.Provider == nil {
		return "", ErrOff
	}
	price := s.opts.Prices[plan]
	if price == "" {
		return "", &InvalidError{Field: "plan", Message: "plan must be one this server offers"}
	}
	if err := checkLanguage(language); err != nil {
		return "", err
	}
	var (
		bill     tenants.Billing
		customer *billingdb.BillingCustomer
	)
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		if bill, err = tenants.BillingOf(ctx, tx); err != nil {
			return err
		}
		q := billingdb.New(tx)
		if customer, err = customerOf(ctx, q); err != nil {
			return err
		}
		subs, err := q.ListSubscriptions(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(subs, holdsPlace) {
			return ErrAlreadySubscribed
		}
		return nil
	})
	if err != nil {
		return "", wrap("starting a subscription", err)
	}
	if bill.Status == tenants.BillingComped {
		return "", ErrNotNeeded
	}
	if customer == nil {
		if customer, err = s.makeCustomer(ctx, user, m, language); err != nil {
			return "", err
		}
	}
	c := Checkout{
		TenantID: m.Tenant.ID, CustomerID: customer.ProviderCustomerID, PriceID: price, Language: language,
		SuccessURL: s.returnURL(language, "done"), CancelURL: s.returnURL(language, "cancelled"),
	}
	if bill.Status == tenants.BillingTrial && bill.TrialEndsAt != nil && bill.TrialEndsAt.Sub(s.now()) > minTrialLeft {
		end := *bill.TrialEndsAt
		c.TrialEnd = &end
	}
	link, err := s.opts.Provider.CreateCheckout(ctx, c)
	if err != nil {
		return "", err
	}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "billing.checkout_started",
			EntityType: "tenant", EntityID: m.Tenant.ID, Metadata: map[string]any{"plan": plan},
		})
	})
	if err != nil {
		return "", wrap("recording a subscription started", err)
	}
	return link, nil
}

// makeCustomer makes the workspace's customer in Stripe and keeps it.
// Stripe is called outside any transaction: two owners at once make two
// customers, and the one kept first is used.
func (s *Service) makeCustomer(ctx context.Context, user auth.User, m tenants.Membership, language string) (*billingdb.BillingCustomer, error) {
	in := Customer{TenantID: m.Tenant.ID, Name: m.Tenant.Name, Language: language}
	if user.Email != nil {
		in.Email = *user.Email
	}
	id, err := s.opts.Provider.CreateCustomer(ctx, in)
	if err != nil {
		return nil, err
	}
	var customer *billingdb.BillingCustomer
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		c, err := q.InsertCustomer(ctx, billingdb.InsertCustomerParams{ProviderCustomerID: id, CreatedBy: user.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			customer, err = customerOf(ctx, q)
			if err == nil && customer == nil {
				err = errors.New("no customer after making one")
			}
			return err
		}
		if err != nil {
			return err
		}
		customer = &c
		// The owner's address and the workspace's name went to Stripe:
		// recorded, without either.
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "billing.customer_created",
			EntityType: "tenant", EntityID: m.Tenant.ID,
		})
	})
	return customer, wrap("keeping the customer", err)
}

// Portal returns a link to Stripe's customer portal for the workspace.
func (s *Service) Portal(ctx context.Context, user auth.User, m tenants.Membership, language string) (string, error) {
	if err := allowed(m); err != nil {
		return "", err
	}
	if s.opts.Provider == nil {
		return "", ErrOff
	}
	if err := checkLanguage(language); err != nil {
		return "", err
	}
	var customer *billingdb.BillingCustomer
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		customer, err = customerOf(ctx, billingdb.New(tx))
		return err
	})
	if err != nil {
		return "", wrap("reading the customer", err)
	}
	if customer == nil {
		return "", ErrNoCustomer
	}
	return s.opts.Provider.PortalLink(ctx, customer.ProviderCustomerID, s.returnURL(language, "portal"), language)
}
