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

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// BillingStatus is where a tenant stands with paying for Writ (decision
// 0064). The values match the CHECK constraint on tenants.billing_status
// and the BillingStatus enum in the API contract.
type BillingStatus string

// The billing statuses. Billing through Stripe adds more (issue #130).
const (
	// BillingComped is a workspace that does not pay and is never
	// read-only: the pilot, every workspace made before the trial, and
	// campaigns until their terms are settled.
	BillingComped BillingStatus = "comped"
	// BillingTrial is a workspace on its free trial, until TrialEndsAt.
	BillingTrial BillingStatus = "trial"
)

// TrialLength is how long a new workspace's free trial lasts.
const TrialLength = 14 * 24 * time.Hour

// Billing is a tenant's billing status and, on a trial, when it ends.
type Billing struct {
	Status BillingStatus
	// TrialEndsAt is set exactly when Status is BillingTrial.
	TrialEndsAt *time.Time
}

// ReadOnly reports whether the workspace is read-only at now: its trial
// has ended. A read-only workspace's team can still read and export its
// data but not change it, and nothing is sent on its behalf.
func (b Billing) ReadOnly(now time.Time) bool {
	return b.Status == BillingTrial && b.TrialEndsAt != nil && !now.Before(*b.TrialEndsAt)
}

// newBilling is the billing a new tenant of the kind starts with: a trial
// of TrialLength from now, except for a campaign, which is comped until
// its terms are settled (decision 0064).
func newBilling(kind Kind, now time.Time) Billing {
	if kind == KindCampaign {
		return Billing{Status: BillingComped}
	}
	end := now.Add(TrialLength).UTC().Truncate(time.Microsecond)
	return Billing{Status: BillingTrial, TrialEndsAt: &end}
}

func billingFromRow(status string, trialEndsAt *time.Time) Billing {
	return Billing{Status: BillingStatus(status), TrialEndsAt: trialEndsAt}
}

// BillingOf returns the billing of the tenant of tx, which must come from
// database.WithTenant or WithSystem: for background work that must not act
// for a read-only workspace.
func BillingOf(ctx context.Context, tx pgx.Tx) (Billing, error) {
	row, err := tenantsdb.New(tx).CurrentTenantBilling(ctx)
	if err != nil {
		return Billing{}, fmt.Errorf("tenants: reading the tenant's billing: %w", err)
	}
	return billingFromRow(row.BillingStatus, row.TrialEndsAt), nil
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
		return err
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

// TrialNotice is an email to a workspace's owners about its trial.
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
// database.WithSystem with no tenant, for the daily notices only.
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

// RecordTrialNotice records that the notice for the trial ending at end
// is going out for the tenant of tx, and reports false if it went before.
func RecordTrialNotice(ctx context.Context, tx pgx.Tx, notice TrialNotice, end time.Time) (bool, error) {
	_, err := tenantsdb.New(tx).RecordTrialNotice(ctx, tenantsdb.RecordTrialNoticeParams{Kind: string(notice), TrialEndsAt: end})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("tenants: recording a trial notice: %w", err)
	}
	return true, nil
}

// ActiveOwners lists the users who are active owners of the tenant of tx.
func ActiveOwners(ctx context.Context, tx pgx.Tx) ([]uuid.UUID, error) {
	ids, err := tenantsdb.New(tx).ActiveOwners(ctx)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing owners: %w", err)
	}
	return ids, nil
}
