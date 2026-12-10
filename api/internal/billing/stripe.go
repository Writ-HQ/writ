package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
)

// Stripe is the Provider in production: Stripe's API on Writ's own
// account, through its Go SDK, pinned to the SDK's API version
// (stripe.APIVersion), which the billing webhook endpoint must use too
// (docs/runbooks/stripe.md).
type Stripe struct {
	client *stripe.Client
}

// NewStripe returns Stripe with a secret or restricted key. baseURL
// replaces Stripe's address in tests; empty is Stripe's own.
func NewStripe(key, baseURL string) *Stripe {
	var opts []stripe.ClientOption
	if baseURL != "" {
		retries := int64(0)
		opts = append(opts, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
			URL: stripe.String(baseURL), HTTPClient: &http.Client{Timeout: 10 * time.Second}, MaxNetworkRetries: &retries,
		})))
	}
	return &Stripe{client: stripe.NewClient(key, opts...)}
}

// providerError turns Stripe's errors into ErrProviderUnavailable, keeping
// the cause (Stripe's error type and code, never its message, which can
// echo what was sent).
func providerError(what string, err error) error {
	var se *stripe.Error
	if errors.As(err, &se) {
		return fmt.Errorf("%w: %s: status %d, %s %s", ErrProviderUnavailable, what, se.HTTPStatusCode, se.Type, se.Code)
	}
	return fmt.Errorf("%w: %s: %w", ErrProviderUnavailable, what, err)
}

// stripeLocale is Stripe's name for a language Writ uses: Canadian
// French for French.
func stripeLocale(language string) string {
	if language == "fr" {
		return "fr-CA"
	}
	return "en"
}

// metadataTenant is the metadata key naming the workspace on Stripe's
// objects, so Writ's own staff can find it in Stripe's Dashboard.
const metadataTenant = "writ_tenant_id"

// CreateCustomer makes the customer, named for the workspace.
func (s *Stripe) CreateCustomer(ctx context.Context, c Customer) (string, error) {
	params := &stripe.CustomerCreateParams{
		Name:             stripe.String(c.Name),
		PreferredLocales: []*string{stripe.String(stripeLocale(c.Language))},
		Metadata:         map[string]string{metadataTenant: c.TenantID.String()},
	}
	if c.Email != "" {
		params.Email = stripe.String(c.Email)
	}
	cus, err := s.client.V1Customers.Create(ctx, params)
	if err != nil {
		return "", providerError("creating a customer", err)
	}
	return cus.ID, nil
}

// CreateCheckout makes a Checkout Session in subscription mode for the
// price, which is in Canadian dollars. Stripe Tax works out GST, HST or
// QST from the billing address Checkout asks for, and a business may give
// its tax number. The workspace's id goes on the subscription's metadata.
func (s *Stripe) CreateCheckout(ctx context.Context, c Checkout) (string, error) {
	sub := &stripe.CheckoutSessionCreateSubscriptionDataParams{
		Metadata: map[string]string{metadataTenant: c.TenantID.String()},
	}
	if c.TrialEnd != nil {
		sub.TrialEnd = stripe.Int64(c.TrialEnd.Unix())
	}
	params := &stripe.CheckoutSessionCreateParams{
		Mode:                     stripe.String("subscription"),
		Customer:                 stripe.String(c.CustomerID),
		LineItems:                []*stripe.CheckoutSessionCreateLineItemParams{{Price: stripe.String(c.PriceID), Quantity: stripe.Int64(1)}},
		AutomaticTax:             &stripe.CheckoutSessionCreateAutomaticTaxParams{Enabled: stripe.Bool(true)},
		BillingAddressCollection: stripe.String("required"),
		CustomerUpdate: &stripe.CheckoutSessionCreateCustomerUpdateParams{
			Address: stripe.String("auto"), Name: stripe.String("auto"),
		},
		TaxIDCollection:   &stripe.CheckoutSessionCreateTaxIDCollectionParams{Enabled: stripe.Bool(true)},
		SubscriptionData:  sub,
		SuccessURL:        stripe.String(c.SuccessURL),
		CancelURL:         stripe.String(c.CancelURL),
		Locale:            stripe.String(stripeLocale(c.Language)),
		ClientReferenceID: stripe.String(c.TenantID.String()),
	}
	cs, err := s.client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return "", providerError("making a checkout link", err)
	}
	return cs.URL, nil
}

// PortalLink makes a customer portal session with the account's default
// portal configuration (set in Stripe's Dashboard: docs/runbooks/stripe.md).
func (s *Stripe) PortalLink(ctx context.Context, customerID, returnURL, language string) (string, error) {
	ps, err := s.client.V1BillingPortalSessions.Create(ctx, &stripe.BillingPortalSessionCreateParams{
		Customer: stripe.String(customerID), ReturnURL: stripe.String(returnURL), Locale: stripe.String(stripeLocale(language)),
	})
	if err != nil {
		return "", providerError("opening the portal", err)
	}
	return ps.URL, nil
}

// planInterval is how often each plan's price must recur.
var planInterval = map[Plan]stripe.PriceRecurringInterval{
	Monthly: stripe.PriceRecurringIntervalMonth,
	Yearly:  stripe.PriceRecurringIntervalYear,
}

// CheckPrices reads each plan's price from Stripe (the key needs read
// access to prices) and checks it is active, in Canadian dollars, and
// recurs once a month or once a year as its plan says.
func (s *Stripe) CheckPrices(ctx context.Context, prices Prices) error {
	for _, plan := range prices.Plans() {
		p, err := s.client.V1Prices.Retrieve(ctx, prices[plan], nil)
		if err != nil {
			var se *stripe.Error
			if errors.As(err, &se) && se.HTTPStatusCode == http.StatusNotFound {
				return fmt.Errorf("%w: the %s price is not in Stripe", ErrPriceMismatch, plan)
			}
			return providerError("reading the "+string(plan)+" price", err)
		}
		switch {
		case !p.Active:
			return fmt.Errorf("%w: the %s price is archived", ErrPriceMismatch, plan)
		case p.Currency != stripe.CurrencyCAD:
			return fmt.Errorf("%w: the %s price is in %q, not cad", ErrPriceMismatch, plan, p.Currency)
		case p.Recurring == nil || p.Recurring.Interval != planInterval[plan] || p.Recurring.IntervalCount != 1:
			return fmt.Errorf("%w: the %s price does not recur once a %s", ErrPriceMismatch, plan, planInterval[plan])
		}
	}
	return nil
}
