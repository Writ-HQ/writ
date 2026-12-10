package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/billing/billingdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/stripehook"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// EventArgs is a job to work through one event Stripe sent about a
// workspace's subscription. It carries ids only; the event is in
// billing_events.
type EventArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	EventID  uuid.UUID `json:"event_id"`
}

// Kind names the job.
func (EventArgs) Kind() string { return "billing.event" }

// InsertOpts tries an event for about a day.
func (EventArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 12} }

// EventWorker works through an event: it keeps the subscription as Stripe
// says it is, and sets the workspace's billing status from its
// subscriptions, at most once.
type EventWorker struct {
	river.WorkerDefaults[EventArgs]
	DB database.Beginner
	// Prices name the plans, to tell which a subscription is on.
	Prices Prices
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// subscriptionObject is the part of Stripe's subscription Writ reads.
type subscriptionObject struct {
	ID                string `json:"id"`
	Customer          string `json:"customer"`
	Status            string `json:"status"`
	CancelAtPeriodEnd bool   `json:"cancel_at_period_end"`
	Items             struct {
		Data []struct {
			Price struct {
				ID string `json:"id"`
			} `json:"price"`
			// CurrentPeriodEnd is on the item since Stripe's API version
			// 2025-03-31.
			CurrentPeriodEnd int64 `json:"current_period_end"`
		} `json:"data"`
	} `json:"items"`
}

// stripeCanceled is Stripe's status for a subscription that is over for
// good: Stripe never starts it again.
const stripeCanceled = "canceled"

// statusOf reads Stripe's subscription status. A subscription whose first
// payment never went through (incomplete, incomplete_expired) is pending,
// and changes nothing: the workspace never had it. Paused, which Writ
// does not use, is ended: nothing is being paid.
func statusOf(stripeStatus string) SubscriptionStatus {
	switch stripeStatus {
	case "active", "trialing":
		return SubscriptionActive
	case "past_due", "unpaid":
		return SubscriptionPastDue
	case stripeCanceled, stripePaused:
		return SubscriptionEnded
	}
	return SubscriptionPending
}

// rank orders statuses along a subscription's life, for events Stripe
// made in the same second (its times are whole seconds): the one further
// along wins. A subscription goes from pending to active or past due, and
// back and forth between those, before it ends.
func (s SubscriptionStatus) rank() int {
	switch s {
	case SubscriptionActive, SubscriptionPastDue:
		return 1
	case SubscriptionEnded:
		return 2
	}
	return 0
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

// Work applies the event and clears its payload.
func (w *EventWorker) Work(ctx context.Context, job *river.Job[EventArgs]) error {
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	return database.WithSystem(ctx, w.DB, job.Args.TenantID, func(tx pgx.Tx) error {
		q := billingdb.New(tx)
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
		var e stripehook.Event
		if err := json.Unmarshal(row.Payload, &e); err != nil {
			return fmt.Errorf("billing: reading a kept event: %w", err)
		}
		var sub subscriptionObject
		if err := json.Unmarshal(e.Data.Object, &sub); err != nil {
			return fmt.Errorf("billing: reading a kept subscription: %w", err)
		}
		if subscriptionIDShape.MatchString(sub.ID) {
			if err := w.recordSubscription(ctx, q, sub, time.Unix(e.Created, 0)); err != nil {
				return err
			}
			if err := w.setStatus(ctx, tx, q, job.Args.TenantID, now()); err != nil {
				return err
			}
		}
		return q.FinishEvent(ctx, row.ID)
	})
}

// recordSubscription records the subscription as the event says, unless
// a later event already said otherwise, or an event of the same second
// took it further along (rank), or it was cancelled: Stripe never starts
// a cancelled subscription again.
func (w *EventWorker) recordSubscription(ctx context.Context, q *billingdb.Queries, sub subscriptionObject, at time.Time) error {
	status := statusOf(sub.Status)
	var (
		plan *string
		end  *time.Time
	)
	if len(sub.Items.Data) > 0 {
		item := sub.Items.Data[0]
		if p, ok := w.Prices.planOf(item.Price.ID); ok {
			s := string(p)
			plan = &s
		}
		if item.CurrentPeriodEnd > 0 {
			t := time.Unix(item.CurrentPeriodEnd, 0).UTC()
			end = &t
		}
	}
	providerStatus := sub.Status
	if providerStatus == "" || len(providerStatus) > 50 {
		providerStatus = "unknown"
	}
	existing, err := q.GetSubscriptionForUpdate(ctx, sub.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return q.InsertSubscription(ctx, billingdb.InsertSubscriptionParams{
			ProviderSubscriptionID: sub.ID, Status: string(status), ProviderStatus: providerStatus, Plan: plan,
			CurrentPeriodEnd: end, CancelAtPeriodEnd: sub.CancelAtPeriodEnd, StateAt: at,
		})
	}
	if err != nil {
		return err
	}
	was := SubscriptionStatus(existing.Status)
	switch {
	case at.Before(existing.StateAt),
		at.Equal(existing.StateAt) && status.rank() < was.rank(),
		was == SubscriptionEnded && existing.ProviderStatus == stripeCanceled:
		return nil
	}
	return q.UpdateSubscription(ctx, billingdb.UpdateSubscriptionParams{
		ID: existing.ID, Status: string(status), ProviderStatus: providerStatus, Plan: plan,
		CurrentPeriodEnd: end, CancelAtPeriodEnd: sub.CancelAtPeriodEnd, StateAt: at,
	})
}

// setStatus sets the workspace's billing status from its subscriptions,
// and records a change in its audit log: the status the workspace now
// has, which is its trial again if a subscription ended before the
// trial's end.
func (w *EventWorker) setStatus(ctx context.Context, tx pgx.Tx, q *billingdb.Queries, tenant uuid.UUID, now time.Time) error {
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
