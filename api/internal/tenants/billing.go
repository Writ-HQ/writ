package tenants

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// BillingStatus is where a tenant stands with paying for Writ (decision
// 0064). The values match the CHECK constraint on tenants.billing_status
// and the BillingStatus enum in the API contract.
type BillingStatus string

// The billing statuses. Active, past due and ended come from Helcim
// (decisions 0065 and 0087).
const (
	// BillingComped is a workspace that does not pay and is never
	// read-only: the pilot, every workspace made before the trial, and
	// campaigns until their terms are settled.
	BillingComped BillingStatus = "comped"
	// BillingTrial is a workspace on its free trial, until TrialEndsAt.
	BillingTrial BillingStatus = "trial"
	// BillingActive is a workspace whose subscription is paid, or starts
	// once its trial ends.
	BillingActive BillingStatus = "active"
	// BillingPastDue is a workspace whose payment failed: read-only once
	// GraceEndsAt passes, unless it is paid first.
	BillingPastDue BillingStatus = "past_due"
	// BillingEnded is a workspace whose subscription is over: read-only
	// until an owner subscribes again.
	BillingEnded BillingStatus = "ended"
)

// GracePeriod is how long a workspace whose payment failed keeps working
// for an owner to change the card, which pays it (decisions 0065 and
// 0087).
const GracePeriod = 14 * 24 * time.Hour

// TrialLength is how long a new workspace's free trial lasts.
const TrialLength = 14 * 24 * time.Hour

// Billing is a tenant's billing status and, on a trial, when it ends, or,
// past due, when its grace ends.
type Billing struct {
	Status BillingStatus
	// TrialEndsAt is set exactly when Status is BillingTrial.
	TrialEndsAt *time.Time
	// GraceEndsAt is set exactly when Status is BillingPastDue.
	GraceEndsAt *time.Time
	// SuspendedAt is when a platform administrator suspended the
	// workspace, if it is suspended (decision 0077), whatever its status.
	SuspendedAt *time.Time
}

// Suspended reports whether a platform administrator has suspended the
// workspace.
func (b Billing) Suspended() bool { return b.SuspendedAt != nil }

// ReadOnly reports whether the workspace is read-only at now: it is
// suspended, its trial has ended, its subscription has, or its payment is
// late past the grace period. A read-only workspace's team can still read and export its data
// but not change it, and Writ sends no mailings, posts or automatic
// messages for it.
func (b Billing) ReadOnly(now time.Time) bool {
	if b.Suspended() {
		return true
	}
	switch b.Status {
	case BillingTrial:
		return b.TrialEndsAt != nil && !now.Before(*b.TrialEndsAt)
	case BillingPastDue:
		return b.GraceEndsAt != nil && !now.Before(*b.GraceEndsAt)
	case BillingEnded:
		return true
	}
	return false
}

// newBilling is the billing a new tenant of the kind starts with. With
// trials on, a trial of TrialLength from now, except for a campaign,
// which is comped until its terms are settled. With them off (until Writ
// has billing), comped (decision 0064).
func newBilling(trials bool, kind Kind, now time.Time) Billing {
	if !trials || kind == KindCampaign {
		return Billing{Status: BillingComped}
	}
	end := now.Add(TrialLength).UTC().Truncate(time.Microsecond)
	return Billing{Status: BillingTrial, TrialEndsAt: &end}
}

// billingFromRow reads a tenant's billing. The database keeps a trial's
// end once a subscription starts (set_tenant_subscription gives the rest
// of the trial back if it is cancelled early), but only a trial has one
// here.
func billingFromRow(status string, trialEndsAt, graceEndsAt, suspendedAt *time.Time) Billing {
	b := Billing{Status: BillingStatus(status), GraceEndsAt: graceEndsAt, SuspendedAt: suspendedAt}
	if b.Status == BillingTrial {
		b.TrialEndsAt = trialEndsAt
	}
	return b
}

// BillingOf returns the billing of the tenant of tx, which must come from
// database.WithTenant or WithSystem: for background work that must not act
// for a read-only workspace.
func BillingOf(ctx context.Context, tx pgx.Tx) (Billing, error) {
	row, err := tenantsdb.New(tx).CurrentTenantBilling(ctx)
	if err != nil {
		return Billing{}, fmt.Errorf("tenants: reading the tenant's billing: %w", err)
	}
	return billingFromRow(row.BillingStatus, row.TrialEndsAt, row.GraceEndsAt, row.SuspendedAt), nil
}

// ReadOnlyNow reports whether the tenant of tx is read-only at now
// (Billing.ReadOnly).
func ReadOnlyNow(ctx context.Context, tx pgx.Tx, now time.Time) (bool, error) {
	b, err := BillingOf(ctx, tx)
	if err != nil {
		return false, err
	}
	return b.ReadOnly(now), nil
}

// SetSubscriptionStatus sets the billing status of the tenant of tx from
// what its subscription is: active, past due or ended (decision 0065).
// tx must come from database.WithSystem or WithTenant. Past due starts a
// grace period of GracePeriod from now, unless the tenant is past due
// already. Ended before a trial's end is the trial again. A comped tenant
// is not changed. It reports whether the status changed.
func SetSubscriptionStatus(ctx context.Context, tx pgx.Tx, status BillingStatus, now time.Time) (bool, error) {
	var grace *time.Time
	switch status {
	case BillingActive, BillingEnded:
	case BillingPastDue:
		end := now.Add(GracePeriod).UTC().Truncate(time.Microsecond)
		grace = &end
	default:
		return false, fmt.Errorf("tenants: %q is not a subscription status", status)
	}
	changed, err := tenantsdb.New(tx).SetTenantSubscription(ctx, tenantsdb.SetTenantSubscriptionParams{Status: string(status), GraceEndsAt: grace})
	if err != nil {
		return false, fmt.Errorf("tenants: setting the subscription status: %w", err)
	}
	return changed, nil
}

// maxBillingReason is the longest reason set_tenant_billing accepts.
const maxBillingReason = 200

// SetBilling comps a tenant or puts it on a trial ending at trialEndsAt,
// for a platform administrator (decision 0064). The database checks the
// caller and records the change in the tenant's audit log. It returns
// ErrNotFound when there is no such live tenant and ErrForbidden when the
// caller is not a platform administrator.
func (s *Service) SetBilling(ctx context.Context, user auth.User, tenantID uuid.UUID, status BillingStatus, trialEndsAt *time.Time, reason string) error {
	if !user.PlatformAdmin {
		return ErrForbidden
	}
	reason = strings.TrimSpace(reason)
	switch {
	case reason == "":
		return &InvalidError{Field: "reason", Required: true, Message: "reason is required."}
	case utf8.RuneCountInString(reason) > maxBillingReason:
		return &InvalidError{Field: "reason", Message: fmt.Sprintf("reason must be at most %d characters.", maxBillingReason)}
	}
	switch status {
	case BillingComped:
		if trialEndsAt != nil {
			return &InvalidError{Field: "trial_ends_at", Message: "trial_ends_at must be left out when comped."}
		}
	case BillingTrial:
		if trialEndsAt == nil {
			return &InvalidError{Field: "trial_ends_at", Required: true, Message: "trial_ends_at is required for a trial."}
		}
	default:
		return &InvalidError{Field: "status", Message: "status must be comped or trial."}
	}

	var found bool
	err := database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		var err error
		found, err = tenantsdb.New(tx).SetTenantBilling(ctx, tenantsdb.SetTenantBillingParams{
			TenantID: tenantID, Status: string(status), TrialEndsAt: trialEndsAt, Reason: reason,
		})
		if err != nil || !found {
			return err
		}
		return adminlog.Record(ctx, tx, adminlog.Event{
			Action: adminlog.WorkspaceBillingSet, Target: adminlog.TargetTenant, TargetID: tenantID, TenantID: tenantID,
			Reason: reason, Metadata: map[string]any{"status": string(status)},
		})
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42501" {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("tenants: setting billing: %w", err)
	}
	if !found {
		return ErrNotFound
	}
	return nil
}

// TrialNotice is an email to a workspace's owners about its trial, sent
// to each owner at most once for each trial end.
type TrialNotice string

// The notices, each sent at most once for a trial.
const (
	NoticeDays7 TrialNotice = "days_7"
	NoticeDays2 TrialNotice = "days_2"
	NoticeEnded TrialNotice = "ended"
)

// DueNotice returns the notice due at now for a trial ending at end, if
// any: ended once it has ended, else days_2 within two days of the end,
// else days_7 within seven. A notice whose time passed while another was
// due is not sent late: only the latest applies.
func DueNotice(end, now time.Time) (TrialNotice, bool) {
	left := end.Sub(now)
	switch {
	case left <= 0:
		return NoticeEnded, true
	case left <= 2*24*time.Hour:
		return NoticeDays2, true
	case left <= 7*24*time.Hour:
		return NoticeDays7, true
	}
	return "", false
}

// Trial is a tenant on a trial and when it ends.
type Trial struct {
	TenantID uuid.UUID
	EndsAt   time.Time
}

// OnTrial lists every live tenant on a trial. It runs inside
// database.WithSystem with no tenant, for the hourly notices only.
func OnTrial(ctx context.Context, tx pgx.Tx) ([]Trial, error) {
	rows, err := tenantsdb.New(tx).TenantsOnTrial(ctx)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing trials: %w", err)
	}
	out := make([]Trial, len(rows))
	for i, r := range rows {
		out[i] = Trial{TenantID: r.TenantID, EndsAt: r.TrialEndsAt}
	}
	return out, nil
}

// LiveTenants lists every live tenant. It runs inside database.WithSystem
// with no tenant, for jobs that visit each tenant (placing households,
// decision 0075).
func LiveTenants(ctx context.Context, tx pgx.Tx) ([]uuid.UUID, error) {
	ids, err := tenantsdb.New(tx).LiveTenants(ctx)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing live tenants: %w", err)
	}
	return ids, nil
}

// ActiveOwners lists the users who are active owners of the tenant of tx.
func ActiveOwners(ctx context.Context, tx pgx.Tx) ([]uuid.UUID, error) {
	ids, err := tenantsdb.New(tx).ActiveOwners(ctx)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing owners: %w", err)
	}
	return ids, nil
}

// ActiveManagers lists the users who are active owners or admins of the
// tenant of tx.
func ActiveManagers(ctx context.Context, tx pgx.Tx) ([]uuid.UUID, error) {
	ids, err := tenantsdb.New(tx).ActiveManagers(ctx)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing owners and admins: %w", err)
	}
	return ids, nil
}
