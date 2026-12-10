// Package payments takes payments into each workspace's own Stripe
// account (decision 0057). Stripe sits behind Provider, as SES and Meta
// sit behind theirs: Stripe in production, StandIn in development. Card
// details go to Stripe's own pages (Checkout), never to Writ; the money
// goes to the workspace's account, never to Writ's.
package payments

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Errors.
var (
	ErrNotFound      = errors.New("payments: not found")
	ErrForbidden     = errors.New("payments: not allowed")
	ErrInvalidCursor = errors.New("payments: invalid cursor")
	// ErrOff: this server takes no payments (no Stripe key, no stand-in).
	ErrOff = errors.New("payments: Stripe is not set up on this server")
	// ErrNotReady: the workspace has no Stripe account that can take
	// payments yet.
	ErrNotReady = errors.New("payments: the workspace's Stripe account cannot take payments yet")
	// ErrNotConnected: the workspace has no Stripe account.
	ErrNotConnected = errors.New("payments: no Stripe account is connected")
	// ErrProviderUnavailable: Stripe could not be reached, or refused.
	ErrProviderUnavailable = errors.New("payments: Stripe is not answering")
	// ErrWebhookOff: this server takes no webhooks from Stripe.
	ErrWebhookOff = errors.New("payments: Stripe's webhook is not set up on this server")
	// ErrBadSignature: a webhook not signed with the endpoint's secret,
	// or signed too long ago.
	ErrBadSignature = errors.New("payments: the webhook is not from Stripe")
	// ErrBadWebhook: a signed body that is not an event.
	ErrBadWebhook = errors.New("payments: the webhook is not an event")
)

// InvalidError is input that breaks a rule, naming the field.
type InvalidError struct {
	Field    string
	Message  string
	Required bool
}

func (e *InvalidError) Error() string { return "payments: " + e.Message }

func invalid(field, message string) error { return &InvalidError{Field: field, Message: message} }

// Limits.
const (
	MinAmountCents  = 100        // $1
	MaxAmountCents  = 10_000_000 // $100,000
	MaxDescription  = 200
	DefaultPageSize = 25
	MaxPageSize     = 100
	// CheckoutLifetime is how long a payment link lasts: Stripe's longest.
	CheckoutLifetime = 24 * time.Hour
)

// Kind is whether a payment is made once or every month.
type Kind string

// The kinds.
const (
	OneOff  Kind = "one_off"
	Monthly Kind = "monthly"
)

// Status is where a payment is.
type Status string

// The statuses.
const (
	Open       Status = "open"
	Processing Status = "processing"
	Paid       Status = "paid"
	Failed     Status = "failed"
	Expired    Status = "expired"
	Refunded   Status = "refunded"
)

// AccountStatus is whether the workspace can take payments.
type AccountStatus string

// The account statuses.
const (
	NotConnected AccountStatus = "not_connected"
	Onboarding   AccountStatus = "onboarding"
	Active       AccountStatus = "active"
)

// Account is the workspace's Stripe account, as Writ last heard of it.
type Account struct {
	Status           AccountStatus
	DetailsSubmitted bool
	ChargesEnabled   bool
	ConnectedAt      *time.Time
	ConnectedBy      *uuid.UUID
}

// Payment is a payment asked for, or a monthly renewal.
type Payment struct {
	ID                 uuid.UUID
	Kind               Kind
	AmountCents        int64
	Currency           string
	Description        string
	Status             Status
	RefundedCents      int64
	PersonID           *uuid.UUID
	PayerName          *string
	PayerEmail         *string
	CheckoutURL        *string
	ExpiresAt          *time.Time
	PaidAt             *time.Time
	SubscriptionStatus *string
	RequestedBy        *uuid.UUID
	// Purpose is what another module asked for it for, if one did.
	Purpose   *Purpose
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PurposeKind names the module a payment was asked for. The database
// keeps the list closed.
type PurposeKind string

// PurposeMembership is a payment for a membership (decision 0062).
const PurposeMembership PurposeKind = "membership"

// Purpose is what a payment is for, when another module asked for it:
// a kind (PurposeMembership) and that module's id. Payments keeps it
// without knowing what it means, hands it to OnPaid when the payment is
// paid, and gives a monthly payment's renewals the same one.
type Purpose struct {
	Kind PurposeKind
	ID   uuid.UUID
}

// PaidPayment is a payment that has just been paid, for OnPaid: the
// first payment of a link, or a monthly renewal.
type PaidPayment struct {
	PaymentID   uuid.UUID
	Kind        Kind
	AmountCents int64
	Purpose     Purpose
	// Renewal is true for a monthly payment after the first: one the
	// payer did not just choose to make.
	Renewal bool
}

// PaidHook is told, inside the transaction that records it, of each
// payment with a purpose as it is paid. An error rolls the payment back,
// and the event is tried again.
type PaidHook func(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, p PaidPayment) error

// PaymentInput is a payment asked for.
type PaymentInput struct {
	AmountCents int64
	Kind        Kind
	Description string
	PersonID    *uuid.UUID
	// Language is Stripe's page's: "en" or "fr".
	Language string
	// Purpose is set by another module asking for the payment.
	Purpose *Purpose
}

// Options are the service's settings.
type Options struct {
	// Provider is Stripe or the stand-in; nil takes no payments.
	Provider Provider
	// WebhookSecret checks Stripe's webhook; empty takes none.
	WebhookSecret string
	// WebURL is the web app's address, where Stripe sends people back.
	WebURL string
}

// Service is the payments module.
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

func allowed(m tenants.Membership, p tenants.Permission) error {
	if !m.Role.Can(p) {
		return ErrForbidden
	}
	return nil
}

func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("payments: %s: %w", what, err)
}

func pageSize(limit int) int {
	if limit <= 0 {
		return DefaultPageSize
	}
	return min(limit, MaxPageSize)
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

// ctxKey keeps a webhook's raw body.
type rawBodyKey struct{}

// MaxWebhookBytes is the largest webhook body taken.
const MaxWebhookBytes = 1 << 20

// WithRawBody returns ctx carrying a webhook's body as it arrived, which
// its signature is of.
func WithRawBody(ctx context.Context, body []byte) context.Context {
	return context.WithValue(ctx, rawBodyKey{}, body)
}

// RawBody returns the body WithRawBody put in ctx.
func RawBody(ctx context.Context) ([]byte, bool) {
	body, ok := ctx.Value(rawBodyKey{}).([]byte)
	return body, ok
}
