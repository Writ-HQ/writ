package payments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	stripe "github.com/stripe/stripe-go/v87"
)

// Stripe is the Provider in production: Stripe's API through its Go SDK,
// pinned to the SDK's API version (stripe.APIVersion), which Stripe's
// webhook endpoint must use too (docs/runbooks/stripe.md).
type Stripe struct {
	client *stripe.Client
}

// NewStripe returns Stripe with a secret key. baseURL replaces Stripe's
// address in tests; empty is Stripe's own.
func NewStripe(secretKey, baseURL string) *Stripe {
	var opts []stripe.ClientOption
	if baseURL != "" {
		retries := int64(0)
		opts = append(opts, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
			URL: stripe.String(baseURL), HTTPClient: &http.Client{Timeout: 10 * time.Second}, MaxNetworkRetries: &retries,
		})))
	}
	return &Stripe{client: stripe.NewClient(secretKey, opts...)}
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

// CreateAccount makes a Canadian connected account with the full Stripe
// Dashboard, where Stripe is liable for losses and the account pays
// Stripe's fees: what Stripe called a Standard account.
func (s *Stripe) CreateAccount(ctx context.Context, email string) (string, error) {
	params := &stripe.AccountCreateParams{
		Country: stripe.String("CA"),
		Controller: &stripe.AccountCreateControllerParams{
			StripeDashboard: &stripe.AccountCreateControllerStripeDashboardParams{Type: stripe.String("full")},
			Losses:          &stripe.AccountCreateControllerLossesParams{Payments: stripe.String("stripe")},
			Fees:            &stripe.AccountCreateControllerFeesParams{Payer: stripe.String("account")},
		},
	}
	if email != "" {
		params.Email = stripe.String(email)
	}
	a, err := s.client.V1Accounts.Create(ctx, params)
	if err != nil {
		return "", providerError("creating an account", err)
	}
	return a.ID, nil
}

// OnboardingLink makes an account link for onboarding.
func (s *Stripe) OnboardingLink(ctx context.Context, accountID, refreshURL, returnURL string) (string, error) {
	l, err := s.client.V1AccountLinks.Create(ctx, &stripe.AccountLinkCreateParams{
		Account: stripe.String(accountID), RefreshURL: stripe.String(refreshURL), ReturnURL: stripe.String(returnURL),
		Type: stripe.String("account_onboarding"),
	})
	if err != nil {
		return "", providerError("making an onboarding link", err)
	}
	return l.URL, nil
}

// Account reads the account.
func (s *Stripe) Account(ctx context.Context, accountID string) (AccountState, error) {
	a, err := s.client.V1Accounts.GetByID(ctx, accountID, nil)
	if err != nil {
		return AccountState{}, providerError("reading an account", err)
	}
	return AccountState{DetailsSubmitted: a.DetailsSubmitted, ChargesEnabled: a.ChargesEnabled}, nil
}

// CreateCheckout makes a Checkout Session on the connected account (the
// Stripe-Account header): a direct charge, the money the account's. The
// payment's id goes in the session's metadata and client_reference_id,
// which is all Writ tells Stripe about it besides the amount, the
// description and, if known, the address.
func (s *Stripe) CreateCheckout(ctx context.Context, accountID string, c Checkout) (CheckoutSession, error) {
	price := &stripe.CheckoutSessionCreateLineItemPriceDataParams{
		Currency:    stripe.String("cad"),
		UnitAmount:  stripe.Int64(c.AmountCents),
		ProductData: &stripe.CheckoutSessionCreateLineItemPriceDataProductDataParams{Name: stripe.String(c.Description)},
	}
	mode := "payment"
	if c.Kind == Monthly {
		mode = "subscription"
		price.Recurring = &stripe.CheckoutSessionCreateLineItemPriceDataRecurringParams{Interval: stripe.String("month")}
	}
	params := &stripe.CheckoutSessionCreateParams{
		Mode:              stripe.String(mode),
		LineItems:         []*stripe.CheckoutSessionCreateLineItemParams{{PriceData: price, Quantity: stripe.Int64(1)}},
		SuccessURL:        stripe.String(c.SuccessURL),
		CancelURL:         stripe.String(c.CancelURL),
		Locale:            stripe.String(c.Language),
		ClientReferenceID: stripe.String(c.PaymentID.String()),
		Metadata:          map[string]string{"writ_payment_id": c.PaymentID.String()},
		ExpiresAt:         stripe.Int64(c.ExpiresAt.Unix()),
	}
	if c.Email != "" {
		params.CustomerEmail = stripe.String(c.Email)
	}
	params.SetStripeAccount(accountID)
	cs, err := s.client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return CheckoutSession{}, providerError("making a payment link", err)
	}
	return CheckoutSession{ID: cs.ID, URL: cs.URL}, nil
}
