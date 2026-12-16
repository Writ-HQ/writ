// Package billing is how a workspace pays for Writ (decisions 0065 and
// 0087): Helcim, on Writ's own Helcim account, one plan per workspace,
// monthly or yearly. Owners check a card on Helcim's form, which starts
// the subscription, and change the card, switch plan or cancel on Writ's
// billing page. Writ reads the subscriptions back from Helcim (sync.go)
// to set the workspace's billing status (tenants.Billing).
//
// It owns billing_customers, billing_subscriptions and billing_checkouts.
// It is apart from the payments module, through which workspaces take
// money from their own people on their own accounts.
package billing

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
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

// The plans. Their prices are Helcim payment plans, named in
// BILLING_PLANS.
const (
	Monthly Plan = "monthly"
	Yearly  Plan = "yearly"
)

// Plans are the Helcim payment plans this server offers.
type Plans map[Plan]string

// Shapes Writ takes from Helcim.
var (
	planIDShape         = regexp.MustCompile(`^[0-9]{1,18}$`)
	customerCodeShape   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
	subscriptionIDShape = customerCodeShape
	transactionShape    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	cardBrandShape      = regexp.MustCompile(`^[A-Za-z]{1,10}$`)
	last4Shape          = regexp.MustCompile(`^[0-9]{4}$`)
)

// ParsePlans reads BILLING_PLANS: plan=Helcim payment plan id,
// comma-separated, for monthly, yearly or both, each once. Empty is no
// plans.
func ParsePlans(v string) (Plans, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	out := Plans{}
	for part := range strings.SplitSeq(v, ",") {
		plan, id, _ := strings.Cut(strings.TrimSpace(part), "=")
		p := Plan(strings.TrimSpace(plan))
		id = strings.TrimSpace(id)
		if (p != Monthly && p != Yearly) || !planIDShape.MatchString(id) || out[p] != "" {
			return nil, errors.New("BILLING_PLANS: must be monthly=<Helcim plan id>, yearly=<Helcim plan id> or both, each once")
		}
		out[p] = id
	}
	return out, nil
}

// planOf returns the plan with the Helcim plan id, if one has it.
func (p Plans) planOf(id string) (Plan, bool) {
	for plan, planID := range p {
		if planID == id {
			return plan, true
		}
	}
	return "", false
}

// Plans lists the plans offered, monthly first.
func (p Plans) Plans() []Plan {
	out := make([]Plan, 0, len(p))
	for _, plan := range []Plan{Monthly, Yearly} {
		if p[plan] != "" {
			out = append(out, plan)
		}
	}
	return out
}

// SubscriptionStatus is Writ's reading of a subscription's status in
// Helcim (statusOf).
type SubscriptionStatus string

// The subscription statuses.
const (
	// SubscriptionPending is a status Writ does not know; it changes
	// nothing.
	SubscriptionPending SubscriptionStatus = "pending"
	// SubscriptionActive is billing, or waiting for its first charge, or
	// cancelled with paid time left.
	SubscriptionActive SubscriptionStatus = "active"
	// SubscriptionPastDue has a latest payment that did not go through.
	SubscriptionPastDue SubscriptionStatus = "past_due"
	// SubscriptionEnded is over, or paused.
	SubscriptionEnded SubscriptionStatus = "ended"
)

// live reports whether the subscription is one the workspace pays, or
// owes, for.
func (s SubscriptionStatus) live() bool {
	return s == SubscriptionActive || s == SubscriptionPastDue
}

// Helcim's subscription statuses that Writ treats apart.
const (
	helcimPaused    = "paused"
	helcimCancelled = "cancelled"
)

// holdsPlace reports whether a subscription keeps a second from being
// started: one that is live and not cancelled, or paused, which Helcim
// can resume. One cancelled with paid time left does not: a new one
// starts when that time ends (startDay).
func holdsPlace(r billingdb.BillingSubscription) bool {
	if r.CancelAtPeriodEnd {
		return false
	}
	return SubscriptionStatus(r.Status).live() || r.ProviderStatus == helcimPaused
}

// current returns the subscription the owner manages: the latest live
// one not cancelled.
func current(subs []billingdb.BillingSubscription) *billingdb.BillingSubscription {
	for i, r := range subs {
		if SubscriptionStatus(r.Status).live() && !r.CancelAtPeriodEnd {
			return &subs[i]
		}
	}
	return nil
}

// Subscription is a workspace's subscription as Writ last read it.
type Subscription struct {
	Status SubscriptionStatus
	// Plan is nil for a plan this server no longer offers.
	Plan              *Plan
	CurrentPeriodEnd  *time.Time
	CancelAtPeriodEnd bool
}

// Card is the card Writ charges: Helcim's brand code and the last four
// digits.
type Card struct {
	Brand string
	Last4 string
}

// Account is a workspace's billing as the owner sees it.
type Account struct {
	Billing tenants.Billing
	// Subscription is the latest, or nil before the first.
	Subscription *Subscription
	Plans        []Plan
	// Card is nil before the first card check.
	Card *Card
	// CanSubscribe is whether an owner can start a subscription now:
	// plans are on offer, the workspace is not comped, and no
	// subscription holds its place (holdsPlace).
	CanSubscribe bool
}

// CheckoutStart is a card check to show on Helcim's form.
type CheckoutStart struct {
	ID    uuid.UUID
	Token string
	// StandIn: there is no Helcim form; Token is the transaction id.
	StandIn   bool
	ExpiresAt time.Time
}

// Errors.
var (
	ErrForbidden = errors.New("billing: not allowed")
	// ErrOff: this server takes no payments for Writ.
	ErrOff = errors.New("billing: Helcim is not set up on this server")
	// ErrProviderUnavailable: Helcim could not be reached, or refused.
	ErrProviderUnavailable = errors.New("billing: Helcim is not answering")
	// ErrAlreadySubscribed: the workspace has a live or paused
	// subscription.
	ErrAlreadySubscribed = errors.New("billing: the workspace is already subscribed")
	// ErrNotNeeded: the workspace is comped.
	ErrNotNeeded = errors.New("billing: the workspace is comped")
	// ErrNoCustomer: the workspace has never subscribed.
	ErrNoCustomer = errors.New("billing: the workspace has no customer in Helcim")
	// ErrNotSubscribed: the workspace has no live subscription to change.
	ErrNotSubscribed = errors.New("billing: the workspace has no live subscription")
	// ErrCheckoutNotFound: the workspace has no such card check.
	ErrCheckoutNotFound = errors.New("billing: no such card check")
	// ErrCheckoutFailed: the card check ended, was finished, or its
	// transaction does not hold up.
	ErrCheckoutFailed = errors.New("billing: the card check did not go through")
	// ErrWebhookOff: this server takes no webhooks from Helcim.
	ErrWebhookOff = errors.New("billing: Helcim's webhook is not set up on this server")
	// ErrBadSignature: a webhook not signed with the verifier token, or
	// too old.
	ErrBadSignature = errors.New("billing: the webhook is not from Helcim")
	// ErrBadWebhook: a signed body that is not Helcim's notice.
	ErrBadWebhook = errors.New("billing: the webhook is not Helcim's notice")
)

// InvalidError is input that breaks a rule, naming the field.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return "billing: " + e.Message }

// Options are the module's settings.
type Options struct {
	// Provider is Helcim or the stand-in; nil takes no payments for Writ.
	Provider Provider
	// Plans are the plans' Helcim payment plans.
	Plans Plans
	// WebhookVerifier checks Helcim's webhook (base64, as Helcim gives
	// it); empty takes none.
	WebhookVerifier string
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
	return s.opts.Plans.Plans()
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
		if c != nil && c.CardBrand != nil && c.CardLast4 != nil {
			out.Card = &Card{Brand: *c.CardBrand, Last4: *c.CardLast4}
		}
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

func checkLanguage(language string) error {
	if language != "en" && language != "fr" {
		return &InvalidError{Field: "locale", Message: "locale must be en or fr"}
	}
	return nil
}

// checkLifetime is how long a card check can be finished: a little less
// than Helcim's tokens last (60 minutes).
const checkLifetime = 55 * time.Minute

// checkSkew is how much earlier than its checkout a transaction may seem
// made, for clocks that differ.
const checkSkew = 10 * time.Minute

// Checkout starts a card check that subscribes the workspace to the plan
// once finished. The first time, it makes the workspace's customer.
func (s *Service) Checkout(ctx context.Context, user auth.User, m tenants.Membership, plan Plan, language string) (CheckoutStart, error) {
	if err := allowed(m); err != nil {
		return CheckoutStart{}, err
	}
	if s.opts.Provider == nil {
		return CheckoutStart{}, ErrOff
	}
	if s.opts.Plans[plan] == "" {
		return CheckoutStart{}, &InvalidError{Field: "plan", Message: "plan must be one this server offers"}
	}
	if err := checkLanguage(language); err != nil {
		return CheckoutStart{}, err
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
		return CheckoutStart{}, wrap("starting a subscription", err)
	}
	if bill.Status == tenants.BillingComped {
		return CheckoutStart{}, ErrNotNeeded
	}
	if customer == nil {
		if customer, err = s.makeCustomer(ctx, user, m); err != nil {
			return CheckoutStart{}, err
		}
	}
	p := string(plan)
	return s.startCheck(ctx, user, m, customer.ProviderCustomerID, language, "subscribe", &p)
}

// ChangeCard starts a card check whose card becomes the one Writ charges
// once finished.
func (s *Service) ChangeCard(ctx context.Context, user auth.User, m tenants.Membership, language string) (CheckoutStart, error) {
	if err := allowed(m); err != nil {
		return CheckoutStart{}, err
	}
	if s.opts.Provider == nil {
		return CheckoutStart{}, ErrOff
	}
	if err := checkLanguage(language); err != nil {
		return CheckoutStart{}, err
	}
	var customer *billingdb.BillingCustomer
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		customer, err = customerOf(ctx, billingdb.New(tx))
		return err
	})
	if err != nil {
		return CheckoutStart{}, wrap("reading the customer", err)
	}
	if customer == nil {
		return CheckoutStart{}, ErrNoCustomer
	}
	return s.startCheck(ctx, user, m, customer.ProviderCustomerID, language, "card", nil)
}

// startCheck starts Helcim's card check and keeps the checkout. Starting
// one to subscribe is recorded in the audit log.
func (s *Service) startCheck(ctx context.Context, user auth.User, m tenants.Membership, customerCode, language, purpose string, plan *string) (CheckoutStart, error) {
	token, err := s.opts.Provider.StartCheck(ctx, customerCode, language)
	if err != nil {
		return CheckoutStart{}, err
	}
	_, standIn := s.opts.Provider.(*StandIn)
	out := CheckoutStart{Token: token, StandIn: standIn, ExpiresAt: s.now().Add(checkLifetime).UTC().Truncate(time.Microsecond)}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		c, err := billingdb.New(tx).InsertCheckout(ctx, billingdb.InsertCheckoutParams{
			Purpose: purpose, Plan: plan, CreatedBy: user.ID, ExpiresAt: out.ExpiresAt,
		})
		if err != nil {
			return err
		}
		out.ID = c.ID
		if purpose != "subscribe" {
			return nil
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "billing.checkout_started",
			EntityType: "tenant", EntityID: m.Tenant.ID, Metadata: map[string]any{"plan": *plan},
		})
	})
	return out, wrap("keeping a card check", err)
}

// makeCustomer makes the workspace's customer in Helcim and keeps it.
// Helcim is called outside any transaction: two owners at once make two
// customers, and the one kept first is used.
func (s *Service) makeCustomer(ctx context.Context, user auth.User, m tenants.Membership) (*billingdb.BillingCustomer, error) {
	code, err := s.opts.Provider.CreateCustomer(ctx, Customer{TenantID: m.Tenant.ID, Name: m.Tenant.Name})
	if err != nil {
		return nil, err
	}
	var customer *billingdb.BillingCustomer
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		c, err := q.InsertCustomer(ctx, billingdb.InsertCustomerParams{ProviderCustomerID: code, CreatedBy: user.ID})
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
		// The workspace's name went to Helcim: recorded, without it.
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "billing.customer_created",
			EntityType: "tenant", EntityID: m.Tenant.ID,
		})
	})
	return customer, wrap("keeping the customer", err)
}

// startDay is the day a new subscription's first charge is due, in
// Helcim's time zone: today, or the day after a trial ends, or the day a
// cancelled subscription's paid time ends, whichever is latest.
func startDay(bill tenants.Billing, subs []billingdb.BillingSubscription, now time.Time) time.Time {
	start := dayOf(now)
	later := func(d time.Time) {
		if d.After(start) {
			start = d
		}
	}
	if bill.Status == tenants.BillingTrial && bill.TrialEndsAt != nil && bill.TrialEndsAt.After(now) {
		later(dayOf(*bill.TrialEndsAt).AddDate(0, 0, 1))
	}
	for _, r := range subs {
		if r.CancelAtPeriodEnd && SubscriptionStatus(r.Status).live() && r.CurrentPeriodEnd != nil && r.CurrentPeriodEnd.After(now) {
			later(dayOf(*r.CurrentPeriodEnd))
		}
	}
	return start
}

// Finish finishes a card check with the transaction Helcim's form gave:
// it subscribes the workspace, or makes the card the one Writ charges.
// The transaction is read back from Helcim and must be an approved card
// check for the workspace's customer, made after the checkout started,
// and not used before.
func (s *Service) Finish(ctx context.Context, user auth.User, m tenants.Membership, checkoutID uuid.UUID, transactionID string) (Account, error) {
	if err := allowed(m); err != nil {
		return Account{}, err
	}
	if s.opts.Provider == nil {
		return Account{}, ErrOff
	}
	if !transactionShape.MatchString(transactionID) {
		return Account{}, &InvalidError{Field: "transaction_id", Message: "transaction_id is not Helcim's"}
	}
	var (
		checkout billingdb.BillingCheckout
		customer *billingdb.BillingCustomer
		bill     tenants.Billing
		subs     []billingdb.BillingSubscription
	)
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		var err error
		checkout, err = q.GetCheckout(ctx, checkoutID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCheckoutNotFound
		}
		if err != nil {
			return err
		}
		if checkout.FinishedAt != nil || !s.now().Before(checkout.ExpiresAt) {
			return ErrCheckoutFailed
		}
		used, err := q.TransactionUsed(ctx, transactionID)
		if err != nil {
			return err
		}
		if used {
			return ErrCheckoutFailed
		}
		if customer, err = customerOf(ctx, q); err != nil {
			return err
		}
		if bill, err = tenants.BillingOf(ctx, tx); err != nil {
			return err
		}
		subs, err = q.ListSubscriptions(ctx)
		return err
	})
	if err != nil {
		return Account{}, wrap("reading the card check", err)
	}
	if customer == nil {
		return Account{}, ErrCheckoutFailed
	}
	t, err := s.opts.Provider.Transaction(ctx, transactionID)
	if errors.Is(err, ErrNotFound) {
		return Account{}, ErrCheckoutFailed
	}
	if err != nil {
		return Account{}, err
	}
	if !t.approvedCheck() || t.CustomerCode != customer.ProviderCustomerID || t.Created.Before(checkout.CreatedAt.Add(-checkSkew)) {
		return Account{}, ErrCheckoutFailed
	}
	brand, last4 := t.card()
	if checkout.Purpose == "card" {
		if err := s.finishCard(ctx, user, m, checkout, transactionID, brand, last4); err != nil {
			return Account{}, err
		}
		s.retryLatest(ctx, m.Tenant.ID, customer.ProviderCustomerID, current(subs), checkout.ID)
		return s.Get(ctx, user, m)
	}
	if err := s.subscribe(ctx, user, m, checkout, transactionID, customer.ProviderCustomerID, bill, subs, brand, last4); err != nil {
		return Account{}, err
	}
	return s.Get(ctx, user, m)
}

// finishCard keeps the new card and records the change.
func (s *Service) finishCard(ctx context.Context, user auth.User, m tenants.Membership, checkout billingdb.BillingCheckout, transactionID string, brand, last4 *string) error {
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		c, err := q.GetCheckoutForUpdate(ctx, checkout.ID)
		if err != nil {
			return err
		}
		if c.FinishedAt != nil {
			return ErrCheckoutFailed
		}
		if err := q.FinishCheckout(ctx, billingdb.FinishCheckoutParams{ID: c.ID, TransactionID: &transactionID}); err != nil {
			return err
		}
		if err := q.SetCard(ctx, billingdb.SetCardParams{CardBrand: brand, CardLast4: last4}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "billing.card_changed", EntityType: "tenant", EntityID: m.Tenant.ID,
		})
	})
	return wrap("keeping the card", err)
}

// retryLatest asks Helcim to try the current subscription's latest
// payment again on the new card, if it did not go through, and reads
// the subscriptions back. The card is kept whatever happens here: what
// fails is left for the hourly check.
func (s *Service) retryLatest(ctx context.Context, tenant uuid.UUID, customerCode string, sub *billingdb.BillingSubscription, key uuid.UUID) {
	if sub == nil || SubscriptionStatus(sub.Status) != SubscriptionPastDue {
		return
	}
	p, ok, err := s.opts.Provider.LatestPayment(ctx, sub.ProviderSubscriptionID)
	if err != nil || !ok || !p.failed() {
		return
	}
	if s.opts.Provider.RetryPayment(ctx, sub.ProviderSubscriptionID, p.Number, idempotencyKey(key)) != nil {
		return
	}
	sync := syncer{db: s.db, provider: s.opts.Provider, plans: s.opts.Plans, now: s.now}
	_ = sync.customer(ctx, tenant, customerCode)
}

// subscribe starts the subscription at Helcim, then keeps it. If another
// started meanwhile, the new one is cancelled again.
func (s *Service) subscribe(ctx context.Context, user auth.User, m tenants.Membership, checkout billingdb.BillingCheckout,
	transactionID, customerCode string, bill tenants.Billing, subs []billingdb.BillingSubscription, brand, last4 *string,
) error {
	if bill.Status == tenants.BillingComped {
		return ErrNotNeeded
	}
	if slices.ContainsFunc(subs, holdsPlace) {
		return ErrAlreadySubscribed
	}
	if checkout.Plan == nil || s.opts.Plans[Plan(*checkout.Plan)] == "" {
		return ErrCheckoutFailed
	}
	plan := Plan(*checkout.Plan)
	pp, err := s.opts.Provider.Plan(ctx, s.opts.Plans[plan])
	if err != nil {
		return err
	}
	now := s.now()
	ps, err := s.opts.Provider.Subscribe(ctx, NewSubscription{
		PlanID: s.opts.Plans[plan], CustomerCode: customerCode, Start: startDay(bill, subs, now), Amount: pp.RecurringAmount,
	}, idempotencyKey(checkout.ID))
	if err != nil {
		return err
	}
	raced := false
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		// One subscribing at a time per workspace.
		if _, err := q.GetCustomerForUpdate(ctx); err != nil {
			return err
		}
		c, err := q.GetCheckoutForUpdate(ctx, checkout.ID)
		if err != nil {
			return err
		}
		if c.FinishedAt != nil {
			return nil // finished by a request just before this one, with the same subscription
		}
		latest, err := q.ListSubscriptions(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(latest, func(r billingdb.BillingSubscription) bool { return holdsPlace(r) && r.ProviderSubscriptionID != ps.ID }) {
			raced = true
			return nil
		}
		status := SubscriptionActive
		if ps.FailedPayments {
			status = SubscriptionPastDue
		}
		p := string(plan)
		if err := q.InsertSubscription(ctx, billingdb.InsertSubscriptionParams{
			ProviderSubscriptionID: ps.ID, Status: string(status), ProviderStatus: providerStatus(ps.Status), Plan: &p,
			CurrentPeriodEnd: ps.NextBilling, StateAt: s.now(),
		}); err != nil {
			return err
		}
		if err := q.FinishCheckout(ctx, billingdb.FinishCheckoutParams{ID: c.ID, TransactionID: &transactionID}); err != nil {
			return err
		}
		if err := q.SetCard(ctx, billingdb.SetCardParams{CardBrand: brand, CardLast4: last4}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "billing.subscribed",
			EntityType: "tenant", EntityID: m.Tenant.ID, Metadata: map[string]any{"plan": plan},
		}); err != nil {
			return err
		}
		return setStatus(ctx, tx, q, m.Tenant.ID, s.now())
	})
	if err != nil {
		return wrap("keeping the subscription", err)
	}
	if raced {
		if err := s.opts.Provider.Cancel(ctx, ps.ID); err != nil {
			return err
		}
		return ErrAlreadySubscribed
	}
	return nil
}

// providerStatus keeps Helcim's status in the shape the database takes.
func providerStatus(s string) string {
	if s == "" || len(s) > 50 {
		return "unknown"
	}
	return s
}

// Cancel cancels the current subscription at Helcim. The workspace stays
// active until the paid time ends; a subscription past due ends now.
// Cancelling twice changes nothing.
func (s *Service) Cancel(ctx context.Context, user auth.User, m tenants.Membership) (Account, error) {
	if err := allowed(m); err != nil {
		return Account{}, err
	}
	if s.opts.Provider == nil {
		return Account{}, ErrOff
	}
	var sub *billingdb.BillingSubscription
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		subs, err := billingdb.New(tx).ListSubscriptions(ctx)
		if err != nil {
			return err
		}
		if sub = current(subs); sub == nil && !slices.ContainsFunc(subs, cancelledWithTimeLeft(s.now())) {
			return ErrNotSubscribed
		}
		return nil
	})
	if err != nil {
		return Account{}, wrap("reading the subscription", err)
	}
	if sub == nil {
		return s.Get(ctx, user, m)
	}
	if err := s.opts.Provider.Cancel(ctx, sub.ProviderSubscriptionID); err != nil && !errors.Is(err, ErrNotFound) {
		return Account{}, err
	}
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		if err := markCancelled(ctx, q, sub.ProviderSubscriptionID, false, s.now()); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "billing.cancelled", EntityType: "tenant", EntityID: m.Tenant.ID,
		}); err != nil {
			return err
		}
		return setStatus(ctx, tx, q, m.Tenant.ID, s.now())
	})
	if err != nil {
		return Account{}, wrap("keeping the cancellation", err)
	}
	return s.Get(ctx, user, m)
}

func cancelledWithTimeLeft(now time.Time) func(billingdb.BillingSubscription) bool {
	return func(r billingdb.BillingSubscription) bool {
		return r.CancelAtPeriodEnd && SubscriptionStatus(r.Status).live() && r.CurrentPeriodEnd != nil && r.CurrentPeriodEnd.After(now)
	}
}

// markCancelled records a subscription cancelled at Helcim. Unless
// replaced, an active one with paid time left stays active until then;
// otherwise it ends now.
func markCancelled(ctx context.Context, q *billingdb.Queries, id string, replaced bool, now time.Time) error {
	r, err := q.GetSubscriptionForUpdate(ctx, id)
	if err != nil {
		return err
	}
	status := SubscriptionEnded
	if !replaced && SubscriptionStatus(r.Status) == SubscriptionActive && r.CurrentPeriodEnd != nil && r.CurrentPeriodEnd.After(now) {
		status = SubscriptionActive
	}
	return q.UpdateSubscription(ctx, billingdb.UpdateSubscriptionParams{
		ID: r.ID, Status: string(status), ProviderStatus: helcimCancelled, Plan: r.Plan,
		CurrentPeriodEnd: r.CurrentPeriodEnd, CancelAtPeriodEnd: true,
	})
}

// SwitchPlan replaces the current subscription with one on the plan,
// from the next billing date, on the card on file. If Helcim refuses the
// new one, the old stays cancelled with its paid time, and the owner can
// subscribe again.
func (s *Service) SwitchPlan(ctx context.Context, user auth.User, m tenants.Membership, plan Plan) (Account, error) {
	if err := allowed(m); err != nil {
		return Account{}, err
	}
	if s.opts.Provider == nil {
		return Account{}, ErrOff
	}
	if s.opts.Plans[plan] == "" {
		return Account{}, &InvalidError{Field: "plan", Message: "plan must be one this server offers"}
	}
	var (
		sub      *billingdb.BillingSubscription
		customer *billingdb.BillingCustomer
	)
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		subs, err := q.ListSubscriptions(ctx)
		if err != nil {
			return err
		}
		if sub = current(subs); sub == nil {
			return ErrNotSubscribed
		}
		customer, err = customerOf(ctx, q)
		return err
	})
	if err != nil {
		return Account{}, wrap("reading the subscription", err)
	}
	switch {
	case sub.Plan != nil && Plan(*sub.Plan) == plan:
		return Account{}, &InvalidError{Field: "plan", Message: "the workspace is on this plan already"}
	case SubscriptionStatus(sub.Status) == SubscriptionPastDue:
		return Account{}, &InvalidError{Field: "plan", Message: "the plan cannot change while a payment is overdue; change the card first"}
	case customer == nil:
		return Account{}, ErrNotSubscribed
	}
	pp, err := s.opts.Provider.Plan(ctx, s.opts.Plans[plan])
	if err != nil {
		return Account{}, err
	}
	now := s.now()
	start := dayOf(now)
	if sub.CurrentPeriodEnd != nil && sub.CurrentPeriodEnd.After(now) {
		start = dayOf(*sub.CurrentPeriodEnd)
	}
	if err := s.opts.Provider.Cancel(ctx, sub.ProviderSubscriptionID); err != nil && !errors.Is(err, ErrNotFound) {
		return Account{}, err
	}
	ps, subscribeErr := s.opts.Provider.Subscribe(ctx, NewSubscription{
		PlanID: s.opts.Plans[plan], CustomerCode: customer.ProviderCustomerID, Start: start, Amount: pp.RecurringAmount,
	}, idempotencyKey(uuid.New()))
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		if err := markCancelled(ctx, q, sub.ProviderSubscriptionID, subscribeErr == nil, s.now()); err != nil {
			return err
		}
		if subscribeErr == nil {
			p := string(plan)
			if err := q.InsertSubscription(ctx, billingdb.InsertSubscriptionParams{
				ProviderSubscriptionID: ps.ID, Status: string(SubscriptionActive), ProviderStatus: providerStatus(ps.Status), Plan: &p,
				CurrentPeriodEnd: ps.NextBilling, StateAt: s.now(),
			}); err != nil {
				return err
			}
		}
		metadata := map[string]any{"plan": plan}
		action := "billing.plan_changed"
		if subscribeErr != nil {
			action, metadata = "billing.cancelled", nil
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: action, EntityType: "tenant", EntityID: m.Tenant.ID, Metadata: metadata,
		}); err != nil {
			return err
		}
		return setStatus(ctx, tx, q, m.Tenant.ID, s.now())
	})
	if subscribeErr != nil {
		return Account{}, subscribeErr
	}
	if err != nil {
		return Account{}, wrap("keeping the new plan", err)
	}
	return s.Get(ctx, user, m)
}
