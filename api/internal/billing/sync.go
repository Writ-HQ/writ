package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Helcim does not say when a renewal fails or a subscription ends
// (decision 0087), so Writ reads its subscriptions back: every hour all
// of them (SyncWorker), and a customer's when Helcim's webhook names one
// of their transactions (TransactionWorker). Each subscription finds its
// workspace by customer code (find_billing_customer); those of customers
// no workspace has are ignored.

// SyncInterval is how often every subscription is read back.
const SyncInterval = time.Hour

// statusOf reads Helcim's subscription status. Active is past due when
// its latest payment did not go through. Cancelled is still active while
// Writ knows it was cancelled with paid time left (markCancelled). Paused
// is ended, as nothing is paid, but holds its place (holdsPlace).
func statusOf(helcimStatus string, failing bool, existing *billingdb.BillingSubscription, now time.Time) SubscriptionStatus {
	switch helcimStatus {
	case "active", "term_ending":
		if failing {
			return SubscriptionPastDue
		}
		return SubscriptionActive
	case helcimPaused:
		return SubscriptionEnded
	case helcimCancelled, "term_ended":
		if existing != nil && cancelledWithTimeLeft(now)(*existing) && SubscriptionStatus(existing.Status) == SubscriptionActive {
			return SubscriptionActive
		}
		return SubscriptionEnded
	}
	return SubscriptionPending
}

// tenantStatus is the billing status a workspace's subscriptions give it:
// active if any is, else past due if any is, else ended if any is; none
// for a workspace whose subscriptions are all pending, which keeps the
// status it has (a trial, say).
func tenantStatus(subs []billingdb.BillingSubscription) (tenants.BillingStatus, bool) {
	var pastDue, ended bool
	for _, r := range subs {
		switch SubscriptionStatus(r.Status) {
		case SubscriptionActive:
			return tenants.BillingActive, true
		case SubscriptionPastDue:
			pastDue = true
		case SubscriptionEnded:
			ended = true
		}
	}
	switch {
	case pastDue:
		return tenants.BillingPastDue, true
	case ended:
		return tenants.BillingEnded, true
	}
	return "", false
}

// setStatus sets the workspace's billing status from its subscriptions,
// and records a change in its audit log, as Writ's: the status the
// workspace now has, which is its trial again if a subscription ended
// before the trial's end. A comped workspace is never changed.
func setStatus(ctx context.Context, tx pgx.Tx, q *billingdb.Queries, tenant uuid.UUID, now time.Time) error {
	subs, err := q.ListSubscriptions(ctx)
	if err != nil {
		return err
	}
	status, ok := tenantStatus(subs)
	if !ok {
		return nil
	}
	changed, err := tenants.SetSubscriptionStatus(ctx, tx, status, now)
	if err != nil || !changed {
		return err
	}
	b, err := tenants.BillingOf(ctx, tx)
	if err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: tenant, Action: "billing.status_changed", EntityType: "tenant", EntityID: tenant,
		Metadata: map[string]any{"status": b.Status},
	})
}

// syncer reads subscriptions back from Helcim into the workspaces.
type syncer struct {
	db       database.Beginner
	provider Provider
	plans    Plans
	now      func() time.Time
}

func (s syncer) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// tenantOf finds the workspace with the customer code; ok false for none.
func (s syncer) tenantOf(ctx context.Context, customerCode string) (uuid.UUID, bool, error) {
	var tenant uuid.UUID
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		tenant, err = billingdb.New(tx).FindCustomer(ctx, customerCode)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return tenant, err == nil, err
}

// all reads every subscription on the account back.
func (s syncer) all(ctx context.Context) error {
	subs, err := s.provider.Subscriptions(ctx, "")
	if err != nil {
		return err
	}
	byCustomer := map[string][]ProviderSubscription{}
	var order []string
	for _, ps := range subs {
		if _, seen := byCustomer[ps.CustomerCode]; !seen {
			order = append(order, ps.CustomerCode)
		}
		byCustomer[ps.CustomerCode] = append(byCustomer[ps.CustomerCode], ps)
	}
	for _, code := range order {
		tenant, ok, err := s.tenantOf(ctx, code)
		if err != nil {
			return err
		}
		if ok {
			if err := s.apply(ctx, tenant, byCustomer[code]); err != nil {
				return err
			}
		}
	}
	return nil
}

// customer reads one customer's subscriptions back.
func (s syncer) customer(ctx context.Context, tenant uuid.UUID, customerCode string) error {
	subs, err := s.provider.Subscriptions(ctx, customerCode)
	if err != nil {
		return err
	}
	return s.apply(ctx, tenant, subs)
}

// apply keeps the subscriptions as Helcim says they are, then sets the
// workspace's status. Whether a subscription's latest payment failed is
// asked first, outside the transaction, only where Helcim says one has.
func (s syncer) apply(ctx context.Context, tenant uuid.UUID, subs []ProviderSubscription) error {
	failing := map[string]bool{}
	for _, ps := range subs {
		if !ps.FailedPayments || (ps.Status != "active" && ps.Status != "term_ending") {
			continue
		}
		p, ok, err := s.provider.LatestPayment(ctx, ps.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		failing[ps.ID] = ok && p.failed()
	}
	now := s.clock()
	err := database.WithSystem(ctx, s.db, tenant, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
		for _, ps := range subs {
			if !subscriptionIDShape.MatchString(ps.ID) {
				continue
			}
			var plan *string
			if p, ok := s.plans.planOf(ps.PlanID); ok {
				name := string(p)
				plan = &name
			}
			existing, err := q.GetSubscriptionForUpdate(ctx, ps.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				status := statusOf(ps.Status, failing[ps.ID], nil, now)
				if err := q.InsertSubscription(ctx, billingdb.InsertSubscriptionParams{
					ProviderSubscriptionID: ps.ID, Status: string(status), ProviderStatus: providerStatus(ps.Status), Plan: plan,
					CurrentPeriodEnd: ps.NextBilling, StateAt: now,
				}); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			status := statusOf(ps.Status, failing[ps.ID], &existing, now)
			end, cancelled := ps.NextBilling, existing.CancelAtPeriodEnd
			if ps.Status == helcimCancelled || ps.Status == "term_ended" {
				// Helcim's dates for a cancelled subscription say nothing
				// more; Writ keeps the paid time it knew.
				end, cancelled = existing.CurrentPeriodEnd, true
			}
			if err := q.UpdateSubscription(ctx, billingdb.UpdateSubscriptionParams{
				ID: existing.ID, Status: string(status), ProviderStatus: providerStatus(ps.Status), Plan: plan,
				CurrentPeriodEnd: end, CancelAtPeriodEnd: cancelled,
			}); err != nil {
				return err
			}
		}
		return setStatus(ctx, tx, q, tenant, now)
	})
	return wrap("keeping subscriptions from Helcim", err)
}

// SyncArgs is the hourly job that reads every subscription back.
type SyncArgs struct{}

// Kind names the job.
func (SyncArgs) Kind() string { return "billing.sync" }

// InsertOpts runs at most one an hour.
func (SyncArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: SyncInterval}}
}

// SyncJob queues SyncArgs every hour, and when the worker starts.
func SyncJob() *river.PeriodicJob {
	return river.NewPeriodicJob(river.PeriodicInterval(SyncInterval), func() (river.JobArgs, *river.InsertOpts) {
		return SyncArgs{}, nil
	}, &river.PeriodicJobOpts{RunOnStart: true})
}

// SyncWorker reads every subscription back. Without a provider it does
// nothing.
type SyncWorker struct {
	river.WorkerDefaults[SyncArgs]
	DB       database.Beginner
	Provider Provider
	Plans    Plans
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Work reads the subscriptions back.
func (w *SyncWorker) Work(ctx context.Context, _ *river.Job[SyncArgs]) error {
	if w.Provider == nil {
		return nil
	}
	return syncer{db: w.DB, provider: w.Provider, plans: w.Plans, now: w.Now}.all(ctx)
}

// TransactionArgs is a job to read back the subscriptions of the
// customer whose card transaction Helcim's webhook named. It carries
// Helcim's transaction id only.
type TransactionArgs struct {
	TransactionID string `json:"transaction_id"`
}

// Kind names the job.
func (TransactionArgs) Kind() string { return "billing.transaction" }

// InsertOpts tries for about a day, once per transaction however often
// Helcim sends it.
func (TransactionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 12, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}

// TransactionWorker reads a transaction's customer's subscriptions back.
// Without a provider it does nothing.
type TransactionWorker struct {
	river.WorkerDefaults[TransactionArgs]
	DB       database.Beginner
	Provider Provider
	Plans    Plans
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Work reads the transaction, finds its customer's workspace, and reads
// that customer's subscriptions back.
func (w *TransactionWorker) Work(ctx context.Context, job *river.Job[TransactionArgs]) error {
	if w.Provider == nil {
		return nil
	}
	t, err := w.Provider.Transaction(ctx, job.Args.TransactionID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !customerCodeShape.MatchString(t.CustomerCode) {
		return nil
	}
	s := syncer{db: w.DB, provider: w.Provider, plans: w.Plans, now: w.Now}
	tenant, ok, err := s.tenantOf(ctx, t.CustomerCode)
	if err != nil || !ok {
		return err
	}
	if err := s.customer(ctx, tenant, t.CustomerCode); err != nil {
		return fmt.Errorf("billing: reading back after a transaction: %w", err)
	}
	return nil
}
