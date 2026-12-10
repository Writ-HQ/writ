package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
)

// EventArgs is a job to work through one event Stripe sent. It carries
// ids only; the event is in payment_events.
type EventArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	EventID  uuid.UUID `json:"event_id"`
}

// Kind names the job.
func (EventArgs) Kind() string { return "payments.event" }

// InsertOpts tries an event for about a day: a monthly renewal can arrive
// before the payment that started it, and waits for it.
func (EventArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 12} }

// waitAttempts is how many times a renewal waits for its monthly payment
// before it is let go: one Stripe made outside Writ has none.
const waitAttempts = 6

// errNotYet asks River to try the event again later.
var errNotYet = errors.New("payments: the event's payment is not known yet")

// EventWorker works through an event: it records what Stripe said in the
// workspace, as Writ, at most once.
type EventWorker struct {
	river.WorkerDefaults[EventArgs]
	DB database.Beginner
	// OnPaid is told of each payment with a purpose as it is paid
	// (decision 0062); nil tells no one.
	OnPaid PaidHook
}

// Work applies the event and clears its payload.
func (w *EventWorker) Work(ctx context.Context, job *river.Job[EventArgs]) error {
	return database.WithSystem(ctx, w.DB, job.Args.TenantID, func(tx pgx.Tx) error {
		q := paymentsdb.New(tx)
		row, err := q.GetEventForUpdate(ctx, job.Args.EventID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // purged
		}
		if err != nil {
			return err
		}
		if row.ProcessedAt != nil {
			return nil
		}
		var e event
		if err := json.Unmarshal(row.Payload, &e); err != nil {
			return fmt.Errorf("payments: reading a kept event: %w", err)
		}
		a := applier{ctx: ctx, tx: tx, q: q, tenant: job.Args.TenantID, account: e.Account, created: time.Unix(e.Created, 0),
			lastTry: job.Attempt >= waitAttempts, onPaid: w.OnPaid}
		if err := a.apply(e.Type, e.Data.Object); err != nil {
			return err
		}
		return q.FinishEvent(ctx, row.ID)
	})
}

type applier struct {
	ctx     context.Context
	tx      pgx.Tx
	q       *paymentsdb.Queries
	tenant  uuid.UUID
	account string
	created time.Time
	lastTry bool
	onPaid  PaidHook
}

// paid tells OnPaid of a payment just paid, if it has a purpose.
func (a applier) paid(id uuid.UUID, kind Kind, amount int64, purposeKind *string, purposeID uuid.NullUUID, renewal bool) error {
	if a.onPaid == nil || purposeKind == nil || !purposeID.Valid {
		return nil
	}
	return a.onPaid(a.ctx, a.tx, a.tenant, PaidPayment{
		PaymentID: id, Kind: kind, AmountCents: amount, Purpose: Purpose{Kind: *purposeKind, ID: purposeID.UUID}, Renewal: renewal,
	})
}

func (a applier) audit(action, entityType string, id uuid.UUID, metadata map[string]any) error {
	return audit.Record(a.ctx, a.tx, audit.Event{TenantID: a.tenant, Action: action, EntityType: entityType, EntityID: id, Metadata: metadata})
}

// The parts of Stripe's objects Writ reads.
type (
	accountObject struct {
		ID               string `json:"id"`
		ChargesEnabled   bool   `json:"charges_enabled"`
		DetailsSubmitted bool   `json:"details_submitted"`
	}
	checkoutObject struct {
		ID              string  `json:"id"`
		Mode            string  `json:"mode"`
		PaymentStatus   string  `json:"payment_status"`
		PaymentIntent   *string `json:"payment_intent"`
		Subscription    *string `json:"subscription"`
		Invoice         *string `json:"invoice"`
		CustomerDetails *struct {
			Email *string `json:"email"`
			Name  *string `json:"name"`
		} `json:"customer_details"`
	}
	invoiceObject struct {
		ID            string  `json:"id"`
		BillingReason string  `json:"billing_reason"`
		AmountPaid    int64   `json:"amount_paid"`
		Subscription  *string `json:"subscription"`
		PaymentIntent *string `json:"payment_intent"`
		Parent        *struct {
			SubscriptionDetails *struct {
				Subscription *string `json:"subscription"`
			} `json:"subscription_details"`
		} `json:"parent"`
	}
	subscriptionObject struct {
		ID string `json:"id"`
	}
	chargeObject struct {
		PaymentIntent  *string `json:"payment_intent"`
		AmountRefunded int64   `json:"amount_refunded"`
	}
)

func (a applier) apply(kind string, object json.RawMessage) error {
	decode := func(v any) error {
		if err := json.Unmarshal(object, v); err != nil {
			return fmt.Errorf("payments: reading a %s event: %w", kind, err)
		}
		return nil
	}
	switch kind {
	case "account.updated":
		var o accountObject
		if err := decode(&o); err != nil {
			return err
		}
		_, err := a.q.SetAccountStateByProviderID(a.ctx, paymentsdb.SetAccountStateByProviderIDParams{
			ProviderAccountID: o.ID, DetailsSubmitted: o.DetailsSubmitted, ChargesEnabled: o.ChargesEnabled, StateAt: a.created,
		})
		return err
	case "account.application.deauthorized":
		found, err := a.q.FindPaymentAccount(a.ctx, a.account)
		if err != nil {
			return err
		}
		n, err := a.q.DisconnectAccountByProviderID(a.ctx, a.account)
		if err != nil || n == 0 {
			return err
		}
		return a.audit("payment_account.disconnected", "payment_account", found.AccountID, nil)
	case "checkout.session.completed":
		var o checkoutObject
		if err := decode(&o); err != nil {
			return err
		}
		return a.completed(o)
	case "checkout.session.async_payment_succeeded", "checkout.session.async_payment_failed", "checkout.session.expired":
		var o checkoutObject
		if err := decode(&o); err != nil {
			return err
		}
		to, from := Paid, []string{string(Processing)}
		switch kind {
		case "checkout.session.async_payment_failed":
			to = Failed
		case "checkout.session.expired":
			to, from = Expired, []string{string(Open)}
		}
		payment, err := a.q.GetPaymentByCheckoutForUpdate(a.ctx, &o.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		n, err := a.q.SetPaymentStatus(a.ctx, paymentsdb.SetPaymentStatusParams{Status: string(to), CheckoutSessionID: &o.ID, FromStatuses: from})
		if err != nil || n == 0 || to != Paid {
			return err
		}
		if err := a.audit("payment.received", "payment", payment.ID, map[string]any{"kind": payment.Kind, "amount_cents": payment.AmountCents}); err != nil {
			return err
		}
		return a.paid(payment.ID, Kind(payment.Kind), payment.AmountCents, payment.PurposeKind, payment.PurposeID, false)
	case "invoice.paid":
		var o invoiceObject
		if err := decode(&o); err != nil {
			return err
		}
		return a.renewed(o)
	case "customer.subscription.deleted":
		var o subscriptionObject
		if err := decode(&o); err != nil {
			return err
		}
		sub, err := a.q.GetSubscriptionByProviderID(a.ctx, o.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		n, err := a.q.CancelSubscription(a.ctx, o.ID)
		if err != nil || n == 0 {
			return err
		}
		return a.audit("payment_subscription.cancelled", "payment_subscription", sub.ID, nil)
	case "charge.refunded":
		var o chargeObject
		if err := decode(&o); err != nil {
			return err
		}
		if o.PaymentIntent == nil {
			return nil
		}
		r, err := a.q.RecordRefund(a.ctx, paymentsdb.RecordRefundParams{RefundedCents: o.AmountRefunded, PaymentIntentID: o.PaymentIntent})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // not Writ's, or already recorded
		}
		if err != nil {
			return err
		}
		return a.audit("payment.refunded", "payment", r.ID, map[string]any{"refunded_cents": r.RefundedCents, "amount_cents": r.AmountCents})
	}
	return nil
}

// clip keeps what a payer gave Stripe within what the table takes.
func clip(s *string, most int) *string {
	if s == nil || *s == "" {
		return nil
	}
	if utf8.RuneCountInString(*s) <= most {
		return s
	}
	out := string([]rune(*s)[:most])
	return &out
}

// completed records a paid (or processing) payment link: who paid, and
// for a monthly payment, the subscription it started.
func (a applier) completed(o checkoutObject) error {
	payment, err := a.q.GetPaymentByCheckoutForUpdate(a.ctx, &o.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // a link made outside Writ
	}
	if err != nil {
		return err
	}
	if payment.Status != string(Open) && payment.Status != string(Expired) {
		return nil
	}
	status := Processing
	if o.PaymentStatus == "paid" || o.PaymentStatus == "no_payment_required" {
		status = Paid
	}
	var name, email *string
	if o.CustomerDetails != nil {
		name, email = clip(o.CustomerDetails.Name, 300), clip(o.CustomerDetails.Email, 320)
	}
	person := payment.PersonID
	if !person.Valid && email != nil {
		n := ""
		if name != nil {
			n = *name
		}
		id, _, err := contacts.AddPayer(a.ctx, a.tx, n, *email)
		if err != nil {
			return err
		}
		if id != uuid.Nil {
			person = uuid.NullUUID{UUID: id, Valid: true}
		}
	}
	sub := uuid.NullUUID{}
	if o.Mode == "subscription" && o.Subscription != nil {
		id, err := a.q.CreateSubscription(a.ctx, paymentsdb.CreateSubscriptionParams{
			AccountID: payment.AccountID, PersonID: person, ProviderSubscriptionID: *o.Subscription, AmountCents: payment.AmountCents,
		})
		if err != nil {
			return err
		}
		sub = uuid.NullUUID{UUID: id, Valid: true}
	}
	if err := a.q.CompletePayment(a.ctx, paymentsdb.CompletePaymentParams{
		Status: string(status), PaymentIntentID: o.PaymentIntent, InvoiceID: o.Invoice, SubscriptionID: sub,
		PersonID: person, PayerName: name, PayerEmail: email, ID: payment.ID,
	}); err != nil {
		return err
	}
	if status != Paid {
		return nil
	}
	if err := a.audit("payment.received", "payment", payment.ID, map[string]any{"kind": payment.Kind, "amount_cents": payment.AmountCents}); err != nil {
		return err
	}
	return a.paid(payment.ID, Kind(payment.Kind), payment.AmountCents, payment.PurposeKind, payment.PurposeID, false)
}

// renewed records a monthly payment after the first, which its payment
// link recorded.
func (a applier) renewed(o invoiceObject) error {
	if o.BillingReason == "subscription_create" || o.AmountPaid <= 0 {
		return nil
	}
	subID := o.Subscription
	if subID == nil && o.Parent != nil && o.Parent.SubscriptionDetails != nil {
		subID = o.Parent.SubscriptionDetails.Subscription
	}
	if subID == nil {
		return nil
	}
	sub, err := a.q.GetSubscriptionByProviderID(a.ctx, *subID)
	if errors.Is(err, pgx.ErrNoRows) {
		if a.lastTry {
			return nil // started outside Writ
		}
		return errNotYet
	}
	if err != nil {
		return err
	}
	nullSub := uuid.NullUUID{UUID: sub.ID, Valid: true}
	first, err := a.q.FirstPaymentOfSubscription(a.ctx, nullSub)
	if err != nil {
		return err
	}
	invoice := o.ID
	id, err := a.q.InsertRenewal(a.ctx, paymentsdb.InsertRenewalParams{
		AccountID: sub.AccountID, PersonID: sub.PersonID, AmountCents: o.AmountPaid, Description: first.Description,
		InvoiceID: &invoice, PaymentIntentID: o.PaymentIntent, SubscriptionID: nullSub,
		PurposeKind: first.PurposeKind, PurposeID: first.PurposeID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // recorded before
	}
	if err != nil {
		return err
	}
	if err := a.audit("payment.received", "payment", id, map[string]any{"kind": Monthly, "amount_cents": o.AmountPaid}); err != nil {
		return err
	}
	return a.paid(id, Monthly, o.AmountPaid, first.PurposeKind, first.PurposeID, true)
}
