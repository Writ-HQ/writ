package payments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/helcim"
	"github.com/Writ-HQ/writ/api/internal/payments/paymentsdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is monthly payments through the workspace's own Helcim
// account (decision 0089). The pay page charges the first month as it
// charges a payment made once, and Helcim keeps the card on a new
// customer. The job payments.subscribe then starts a Helcim subscription
// from the same day next month, on the workspace's monthly payment plan
// (made the first time). Helcim sends no events for subscriptions, so
// every hour payments.renewals reads each workspace's subscriptions back:
// each month Helcim took becomes a payment of its own, and one cancelled
// in Helcim is cancelled in Writ. The team stops monthly payments in
// Writ; the job payments.stop tells Helcim.

// Subscription statuses (payment_subscriptions.status).
const (
	subStarting  = "starting"
	subActive    = "active"
	subCancelled = "cancelled"
	subFailed    = "failed"
)

// ErrNotStoppable says the payment is not monthly through Helcim, or its
// monthly payments were stopped already.
var ErrNotStoppable = errors.New("payments: there are no monthly payments to stop")

// customerShape is a Helcim customer code Writ keeps.
var customerShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,50}$`)

// firstRenewal is the day Helcim takes the second month of a payment
// paid at paid: the same day next month in Helcim's time zone, or that
// month's last day.
func firstRenewal(paid time.Time) time.Time {
	y, m, d := paid.In(helcim.Zone).Date()
	next := time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC)
	last := next.AddDate(0, 1, -1).Day()
	return time.Date(next.Year(), next.Month(), min(d, last), 0, 0, 0, 0, time.UTC)
}

// subscriptionKey is the idempotency key for starting a subscription:
// Helcim takes 25 characters.
func subscriptionKey(id uuid.UUID) string {
	return strings.ReplaceAll(id.String(), "-", "")[:25]
}

// startMonthly keeps the subscription a monthly payment just paid starts,
// inside the transaction that records the payment, and queues the job
// that starts it in Helcim. Without a customer code on the transaction,
// Helcim kept no card, so it fails at once: only the first month is paid.
func (s *Service) startMonthly(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, payment paymentsdb.Payment,
	person uuid.NullUUID, customerCode string) (uuid.UUID, error) {
	status := subStarting
	var code *string
	if customerShape.MatchString(customerCode) {
		code = &customerCode
	} else {
		status = subFailed
		slog.WarnContext(ctx, "payments: a monthly payment's card was not kept in Helcim", "tenant_id", tenantID,
			"payment_id", payment.ID)
	}
	starts := firstRenewal(s.now())
	sub, err := paymentsdb.New(tx).StartSubscription(ctx, paymentsdb.StartSubscriptionParams{
		AccountID: payment.AccountID, PersonID: person, CustomerCode: code, StartsOn: &starts, AmountCents: payment.AmountCents,
		Status: status,
	})
	if err != nil {
		return uuid.Nil, err
	}
	if status == subFailed {
		return sub.ID, auditSubscription(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "payment_subscription.failed", EntityID: sub.ID, Metadata: map[string]any{"reason": "no_card_kept"},
		})
	}
	_, err = s.inserter.InsertTx(ctx, tx, SubscribeArgs{TenantID: tenantID, SubscriptionID: sub.ID}, nil)
	return sub.ID, err
}

// auditSubscription records e about a subscription.
func auditSubscription(ctx context.Context, tx pgx.Tx, e audit.Event) error {
	e.EntityType = "payment_subscription"
	return audit.Record(ctx, tx, e)
}

// SubscribeArgs is a job to start a monthly payment's later months in
// Helcim. It carries ids only.
type SubscribeArgs struct {
	TenantID       uuid.UUID `json:"tenant_id"`
	SubscriptionID uuid.UUID `json:"subscription_id"`
}

// Kind names the job.
func (SubscribeArgs) Kind() string { return "payments.subscribe" }

// subscribeAttempts is how often the job tries, over about four hours,
// before the later months fail.
const subscribeAttempts = 10

// InsertOpts tries for about four hours.
func (SubscribeArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: subscribeAttempts}
}

// SubscribeWorker starts subscriptions in Helcim.
type SubscribeWorker struct {
	river.WorkerDefaults[SubscribeArgs]
	Service *Service
}

// Work starts the subscription once: one Helcim made on an earlier try
// (found by its customer) is kept, not made again. One the team stopped
// before it started is cancelled in Helcim if it got there.
func (w *SubscribeWorker) Work(ctx context.Context, job *river.Job[SubscribeArgs]) error {
	s := w.Service
	if s.opts.Provider == nil || s.opts.Sealer == nil {
		return nil
	}
	tenantID := job.Args.TenantID
	var sub paymentsdb.PaymentSubscription
	var account paymentsdb.PaymentAccount
	var token, planID string
	err := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		q := paymentsdb.New(tx)
		var err error
		if sub, err = q.GetSubscription(ctx, job.Args.SubscriptionID); err != nil {
			return err
		}
		if account, token, err = s.accountFor(ctx, tx, tenantID, sub.AccountID); err != nil {
			return err
		}
		if account.PlanID != nil {
			planID = *account.PlanID
			return nil
		}
		latest, err := q.LatestPlanID(ctx)
		if err == nil && latest != nil {
			planID = *latest
		}
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("reading a subscription to start", err)
	}
	if sub.Provider != providerHelcim || sub.ProviderSubscriptionID != nil || sub.CustomerCode == nil ||
		(sub.Status != subStarting && !sub.StopPending) {
		return nil
	}
	if token == "" {
		return s.failSubscription(ctx, tenantID, sub.ID, "no_account")
	}
	made, err := s.opts.Provider.SubscriptionsOf(ctx, token, *sub.CustomerCode)
	if err != nil {
		return s.retryOrFail(ctx, job, tenantID, sub.ID, err)
	}
	var found *helcim.Subscription
	for i := range made {
		if !made[i].Ended() {
			found = &made[i]
			break
		}
	}
	if sub.Status == subCancelled {
		// Stopped before it started: cancel what Helcim made, if anything.
		if found != nil {
			if err := s.opts.Provider.CancelSubscription(ctx, token, found.ID); err != nil && !errors.Is(err, errNoSubscription) {
				return err
			}
		}
		return wrap("recording a stop", database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
			return paymentsdb.New(tx).SubscriptionStopped(ctx, sub.ID)
		}))
	}
	if found == nil {
		plan, err := s.opts.Provider.MonthlyPlan(ctx, token, planID)
		if err != nil {
			return s.retryOrFail(ctx, job, tenantID, sub.ID, err)
		}
		if plan != planID || account.PlanID == nil {
			if err := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
				return paymentsdb.New(tx).SetAccountPlan(ctx, paymentsdb.SetAccountPlanParams{PlanID: &plan, ID: account.ID})
			}); err != nil {
				return wrap("keeping the payment plan", err)
			}
		}
		made, err := s.opts.Provider.Subscribe(ctx, token, helcim.NewSubscription{
			PlanID: plan, CustomerCode: *sub.CustomerCode, AmountCents: sub.AmountCents, Start: *sub.StartsOn,
		}, subscriptionKey(sub.ID))
		if err != nil {
			return s.retryOrFail(ctx, job, tenantID, sub.ID, err)
		}
		found = &made
	}
	return wrap("recording a subscription", database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		q := paymentsdb.New(tx)
		row, err := q.SubscriptionStarted(ctx, paymentsdb.SubscriptionStartedParams{ProviderSubscriptionID: &found.ID, ID: sub.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if row.StopPending {
			// Stopped while Helcim was making it.
			_, err := s.inserter.InsertTx(ctx, tx, StopArgs{TenantID: tenantID, SubscriptionID: sub.ID}, nil)
			return err
		}
		return auditSubscription(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "payment_subscription.started", EntityID: sub.ID,
			Metadata: map[string]any{"amount_cents": sub.AmountCents, "starts_on": sub.StartsOn.Format(time.DateOnly)},
		})
	}))
}

// retryOrFail tries again later, unless Helcim refused the token or a
// plan, or this was the last try: then the later months fail, and the
// team sees it on the payment.
func (s *Service) retryOrFail(ctx context.Context, job *river.Job[SubscribeArgs], tenantID, subID uuid.UUID, err error) error {
	reason := ""
	switch {
	case errors.Is(err, ErrTokenRefused):
		reason = "token_refused"
	case errors.Is(err, errPlanUnusable):
		reason = "plan_unusable"
	case job.Attempt >= subscribeAttempts:
		reason = "helcim_unavailable"
	default:
		return err
	}
	slog.WarnContext(ctx, "payments: monthly payments could not be started in Helcim", "tenant_id", tenantID,
		"subscription_id", subID, "reason", reason, "error", err)
	return s.failSubscription(ctx, tenantID, subID, reason)
}

func (s *Service) failSubscription(ctx context.Context, tenantID, subID uuid.UUID, reason string) error {
	return wrap("recording a failed subscription", database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		n, err := paymentsdb.New(tx).SubscriptionFailed(ctx, subID)
		if err != nil || n == 0 {
			return err
		}
		return auditSubscription(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "payment_subscription.failed", EntityID: subID, Metadata: map[string]any{"reason": reason},
		})
	}))
}

// StopMonthly stops the monthly payments a payment belongs to: Writ
// records it now, and the job payments.stop cancels the subscription in
// Helcim.
func (s *Service) StopMonthly(ctx context.Context, user auth.User, m tenants.Membership, paymentID uuid.UUID) (Payment, error) {
	if err := allowed(m, tenants.PaymentRequest); err != nil {
		return Payment{}, err
	}
	var out Payment
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := paymentsdb.New(tx)
		p, err := q.GetPaymentForUpdate(ctx, paymentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !p.SubscriptionID.Valid {
			return ErrNotStoppable
		}
		if err := s.stopTx(ctx, tx, m.Tenant.ID, user.ID, p.SubscriptionID.UUID); err != nil {
			return err
		}
		row, err := q.GetPayment(ctx, paymentID)
		if err != nil {
			return err
		}
		out = s.toPayment(m.Tenant.ID, paymentsdb.ListPaymentsRow(row))
		return nil
	})
	return out, wrap("stopping monthly payments", err)
}

// StopForPurpose stops the monthly payments asked for a purpose, inside
// tx, as userID: when the module that asked ends what they paid for (a
// membership cancelled or deleted; decision 0089).
func (s *Service) StopForPurpose(ctx context.Context, tx pgx.Tx, tenantID, userID uuid.UUID, p Purpose) error {
	ids, err := paymentsdb.New(tx).SubscriptionsOfPurpose(ctx, paymentsdb.SubscriptionsOfPurposeParams{
		PurposeKind: ptrTo(string(p.Kind)), PurposeID: uuid.NullUUID{UUID: p.ID, Valid: true},
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.stopTx(ctx, tx, tenantID, userID, id); err != nil && !errors.Is(err, ErrNotStoppable) {
			return err
		}
	}
	return nil
}

// stopTx stops a subscription in Writ and queues the job that tells
// Helcim.
func (s *Service) stopTx(ctx context.Context, tx pgx.Tx, tenantID, userID, subID uuid.UUID) error {
	sub, err := paymentsdb.New(tx).StopSubscription(ctx, paymentsdb.StopSubscriptionParams{
		CancelledBy: uuid.NullUUID{UUID: userID, Valid: userID != uuid.Nil}, ID: subID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotStoppable
	}
	if err != nil {
		return err
	}
	if err := auditSubscription(ctx, tx, audit.Event{
		TenantID: tenantID, ActorUserID: userID, Action: "payment_subscription.stopped", EntityID: sub.ID,
		Metadata: map[string]any{"amount_cents": sub.AmountCents},
	}); err != nil {
		return err
	}
	_, err = s.inserter.InsertTx(ctx, tx, StopArgs{TenantID: tenantID, SubscriptionID: sub.ID}, nil)
	return err
}

// StopArgs is a job to cancel in Helcim a subscription the team stopped in
// Writ. It carries ids only.
type StopArgs struct {
	TenantID       uuid.UUID `json:"tenant_id"`
	SubscriptionID uuid.UUID `json:"subscription_id"`
}

// Kind names the job.
func (StopArgs) Kind() string { return "payments.stop" }

// StopWorker cancels subscriptions in Helcim.
type StopWorker struct {
	river.WorkerDefaults[StopArgs]
	Service *Service
}

// Work records the months Helcim took before, then cancels the
// subscription. One not made in Helcim yet is left to payments.subscribe;
// without a token, the workspace stops it in Helcim itself (the hourly
// job tries again once a token is connected).
func (w *StopWorker) Work(ctx context.Context, job *river.Job[StopArgs]) error {
	s := w.Service
	if s.opts.Provider == nil || s.opts.Sealer == nil {
		return nil
	}
	tenantID := job.Args.TenantID
	var sub paymentsdb.PaymentSubscription
	var token string
	err := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		var err error
		if sub, err = paymentsdb.New(tx).GetSubscription(ctx, job.Args.SubscriptionID); err != nil {
			return err
		}
		token, err = s.accountToken(ctx, tx, tenantID, sub.AccountID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return wrap("reading a subscription to stop", err)
	}
	if !sub.StopPending || sub.ProviderSubscriptionID == nil || token == "" {
		return nil
	}
	return s.syncSubscription(ctx, tenantID, sub, token)
}

// RenewalsScanArgs starts reading monthly payments back from Helcim in
// every workspace.
type RenewalsScanArgs struct{}

// Kind names the job.
func (RenewalsScanArgs) Kind() string { return "payments.renewals_scan" }

// RenewalsInterval is how often monthly payments are read back: a month
// Helcim took shows in Writ within this time.
const RenewalsInterval = time.Hour

// InsertOpts keeps one scan at a time.
func (RenewalsScanArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: RenewalsInterval}}
}

// RenewalsScanJob runs the scan every hour, and when the worker starts.
func RenewalsScanJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(RenewalsInterval), func() (river.JobArgs, *river.InsertOpts) {
		return RenewalsScanArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// RenewalsScanWorker queues a renewals job for each live workspace.
type RenewalsScanWorker struct {
	river.WorkerDefaults[RenewalsScanArgs]
	DB database.Beginner
}

// Work queues the workspaces' jobs, at most one waiting for each.
func (w *RenewalsScanWorker) Work(ctx context.Context, _ *river.Job[RenewalsScanArgs]) error {
	var ids []uuid.UUID
	err := database.WithSystem(ctx, w.DB, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		ids, err = tenants.LiveTenants(ctx, tx)
		return err
	})
	if err != nil {
		return wrap("listing workspaces", err)
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	for _, id := range ids {
		if _, err := client.Insert(ctx, RenewalsArgs{TenantID: id}, nil); err != nil {
			return wrap("queueing a workspace's renewals", err)
		}
	}
	return nil
}

// RenewalsArgs reads one workspace's monthly payments back from Helcim.
type RenewalsArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
}

// Kind names the job.
func (RenewalsArgs) Kind() string { return "payments.renewals" }

// InsertOpts keeps one job waiting per workspace; the next hour's scan
// tries again.
func (RenewalsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateRetryable,
		rivertype.JobStateScheduled,
	}}}
}

// RenewalsWorker reads a workspace's subscriptions back from Helcim.
type RenewalsWorker struct {
	river.WorkerDefaults[RenewalsArgs]
	Service *Service
}

// Work reads each subscription taking payments, or stopped in Writ and
// not yet in Helcim. A token Helcim refuses is skipped: the workspace
// sees its monthly payments in Helcim until it connects one that works.
func (w *RenewalsWorker) Work(ctx context.Context, job *river.Job[RenewalsArgs]) error {
	s := w.Service
	if s.opts.Provider == nil || s.opts.Sealer == nil {
		return nil
	}
	tenantID := job.Args.TenantID
	type live struct {
		sub   paymentsdb.PaymentSubscription
		token string
	}
	var subs []live
	err := database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		rows, err := paymentsdb.New(tx).LiveHelcimSubscriptions(ctx)
		if err != nil {
			return err
		}
		tokens := map[uuid.UUID]string{}
		for _, r := range rows {
			token, ok := tokens[r.AccountID]
			if !ok {
				if token, err = s.accountToken(ctx, tx, tenantID, r.AccountID); err != nil {
					return err
				}
				tokens[r.AccountID] = token
			}
			if token != "" {
				subs = append(subs, live{sub: r, token: token})
			}
		}
		return nil
	})
	if err != nil {
		return wrap("listing subscriptions", err)
	}
	var errs []error
	for _, l := range subs {
		err := s.syncSubscription(ctx, tenantID, l.sub, l.token)
		switch {
		case errors.Is(err, ErrTokenRefused):
			slog.WarnContext(ctx, "payments: Helcim refused the token reading monthly payments", "tenant_id", tenantID)
			return nil
		case err != nil:
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// syncSubscription reads a subscription back from Helcim: each month it
// took is recorded once, as a payment of its own, and whoever asked for
// the first is told (Renewal). One ended in Helcim is cancelled in Writ;
// one stopped in Writ is cancelled in Helcim. Helcim having no
// subscription by its id changes nothing, as the token may now be another
// account's.
func (s *Service) syncSubscription(ctx context.Context, tenantID uuid.UUID, sub paymentsdb.PaymentSubscription, token string) error {
	h, err := s.opts.Provider.Subscription(ctx, token, *sub.ProviderSubscriptionID)
	if errors.Is(err, errNoSubscription) {
		slog.WarnContext(ctx, "payments: Helcim has no such subscription", "tenant_id", tenantID, "subscription_id", sub.ID)
		return nil
	}
	if err != nil {
		return err
	}
	err = database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		return s.recordMonths(ctx, tx, tenantID, sub, h)
	})
	if err != nil {
		return wrap("recording monthly payments", err)
	}
	if !sub.StopPending {
		return nil
	}
	if !h.Ended() {
		if err := s.opts.Provider.CancelSubscription(ctx, token, h.ID); err != nil && !errors.Is(err, errNoSubscription) {
			return err
		}
	}
	return wrap("recording a stop", database.WithSystem(ctx, s.db, tenantID, func(tx pgx.Tx) error {
		return paymentsdb.New(tx).SubscriptionStopped(ctx, sub.ID)
	}))
}

// recordMonths records the months Helcim took that Writ has not, and an
// end in Helcim, inside tx.
func (s *Service) recordMonths(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, sub paymentsdb.PaymentSubscription, h helcim.Subscription) error {
	q := paymentsdb.New(tx)
	nullSub := uuid.NullUUID{UUID: sub.ID, Valid: true}
	first, err := q.FirstPaymentOfHelcimSubscription(ctx, nullSub)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("payments: subscription %s has no first payment", sub.ID)
	}
	if err != nil {
		return err
	}
	for _, p := range h.Payments {
		amount, ok := p.Cents()
		if !p.Approved() || !ok || amount <= 0 || p.Number <= 0 || p.Number > 100_000 {
			continue
		}
		paid := s.now().UTC().Truncate(time.Microsecond)
		if !p.Processed.IsZero() {
			paid = p.Processed.UTC()
		}
		id, err := q.InsertHelcimRenewal(ctx, paymentsdb.InsertHelcimRenewalParams{
			AccountID: sub.AccountID, PersonID: sub.PersonID, AmountCents: amount, Description: first.Description,
			Language: first.Language, SubscriptionID: nullSub, SubscriptionPayment: pgtype.Int4{Int32: int32(p.Number), Valid: true}, //nolint:gosec // at most 100,000
			PaidAt: &paid, PurposeKind: first.PurposeKind, PurposeID: first.PurposeID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // recorded before
		}
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "payment.received", EntityType: "payment", EntityID: id,
			Metadata: map[string]any{"kind": Monthly, "amount_cents": amount},
		}); err != nil {
			return err
		}
		if s.onPaid != nil && first.PurposeKind != nil && first.PurposeID.Valid {
			if err := s.onPaid(ctx, tx, tenantID, PaidPayment{
				PaymentID: id, Kind: Monthly, AmountCents: amount,
				Purpose: Purpose{Kind: PurposeKind(*first.PurposeKind), ID: first.PurposeID.UUID}, Renewal: true,
			}); err != nil {
				return err
			}
		}
	}
	if !h.Ended() {
		return nil
	}
	n, err := q.SubscriptionEndedInHelcim(ctx, sub.ID)
	if err != nil || n == 0 {
		return err
	}
	return auditSubscription(ctx, tx, audit.Event{
		TenantID: tenantID, Action: "payment_subscription.cancelled", EntityID: sub.ID, Metadata: map[string]any{"in": "helcim"},
	})
}
