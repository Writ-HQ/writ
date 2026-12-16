// Package payments takes payments into each workspace's own Helcim
// account (decisions 0057 and 0088). Helcim sits behind Provider, as SES
// and Meta sit behind theirs: Helcim in production, StandIn in
// development. Card details go to Helcim's own form (HelcimPay.js) in the
// payer's browser, never to Writ; the money goes to the workspace's
// account, never to Writ's. Stripe's webhook and the payments Stripe took
// before stay until they are removed (decision 0088, step 4).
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
	// ErrOff: this server takes no payments (no PAYMENTS_TOKEN_KEY).
	ErrOff = errors.New("payments: payments are not set up on this server")
	// ErrNotReady: the workspace has no Helcim account connected.
	ErrNotReady = errors.New("payments: the workspace has no payment account connected")
	// ErrProviderUnavailable: Helcim could not be reached, or refused.
	ErrProviderUnavailable = errors.New("payments: Helcim is not answering")
	// ErrTokenRefused: Helcim does not accept the workspace's token, or it
	// lacks a permission Writ needs. It also matches
	// ErrProviderUnavailable.
	ErrTokenRefused = errors.New("payments: Helcim refused the token")
	// ErrClosed: a payment link that is paid, has expired, or can no
	// longer be paid (the account was disconnected, or the workspace
	// suspended).
	ErrClosed = errors.New("payments: the payment link cannot be paid")
	// ErrCheckoutFailed: an attempt to pay that ended, or whose
	// transaction does not hold up.
	ErrCheckoutFailed = errors.New("payments: the payment did not go through")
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
	// LinkLifetime is how long a payment link can be paid.
	LinkLifetime = 24 * time.Hour
	// AttemptLifetime is how long one attempt to pay lasts: Helcim's
	// checkout token is good for 60 minutes.
	AttemptLifetime = 60 * time.Minute
	// MaxTokenLength is the longest Helcim API token Writ keeps.
	MaxTokenLength = 500
	// MaxPayerName and MaxPayerEmail are the longest payer's name and
	// address the page takes.
	MaxPayerName  = 300
	MaxPayerEmail = 320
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
	Active       AccountStatus = "active"
)

// Account is the workspace's Helcim account: a token Writ keeps sealed.
type Account struct {
	Status AccountStatus
	// TokenHint is the token's last four characters.
	TokenHint   *string
	ConnectedAt *time.Time
	ConnectedBy *uuid.UUID
}

// Payment is a payment asked for, or a monthly renewal.
type Payment struct {
	ID            uuid.UUID
	Kind          Kind
	AmountCents   int64
	Currency      string
	Description   string
	Status        Status
	RefundedCents int64
	PersonID      *uuid.UUID
	PayerName     *string
	PayerEmail    *string
	// CheckoutURL is the link to send while it can be paid.
	CheckoutURL        *string
	ExpiresAt          *time.Time
	PaidAt             *time.Time
	SubscriptionStatus *string
	// Stoppable says whether the team can stop its monthly payments from
	// Writ: Helcim's, while starting or active (decision 0089).
	Stoppable   bool
	RequestedBy *uuid.UUID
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
// payment with a purpose as it is paid. An error rolls the payment back:
// the payer's page, or the job checking it, tries again.
type PaidHook func(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, p PaidPayment) error

// PaymentInput is a payment asked for.
type PaymentInput struct {
	AmountCents int64
	Kind        Kind
	Description string
	PersonID    *uuid.UUID
	// Language is the payment page's and Helcim's form's: "en" or "fr".
	Language string
	// Purpose is set by another module asking for the payment.
	Purpose *Purpose
}

// Options are the service's settings.
type Options struct {
	// Provider is Helcim or the stand-in; nil takes no payments.
	Provider Provider
	// Sealer keeps the workspaces' tokens and makes payment links; it
	// comes with Provider from Setup.
	Sealer *Sealer
	// WebhookSecret checks Stripe's webhook, for payments Stripe took
	// before Helcim; empty takes none.
	WebhookSecret string
	// WebURL is the web app's address, where payment links go.
	WebURL string
}

// Service is the payments module.
type Service struct {
	db       database.Beginner
	inserter jobs.Inserter
	opts     Options
	now      func() time.Time
	onPaid   PaidHook
}

// NewService returns a Service.
func NewService(db database.Beginner, inserter jobs.Inserter, opts Options) *Service {
	opts.WebURL = strings.TrimRight(opts.WebURL, "/")
	return &Service{db: db, inserter: inserter, opts: opts, now: time.Now}
}

// WhenPaid sets who is told of each payment with a purpose as it is paid
// (decision 0062). It is set after both services exist, because the
// module told (memberships) asks this one for payments.
func (s *Service) WhenPaid(hook PaidHook) { s.onPaid = hook }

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
