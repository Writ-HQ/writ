package tenants

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// ActiveRoles returns the roles of those of the users who are active
// members of the tenant of tx; anyone else is left out. tx must come from
// database.WithTenant. Other modules use it to check that someone they
// are about to name, such as a case's assignee, is on the team, without
// reading memberships themselves.
func ActiveRoles(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) (map[uuid.UUID]Role, error) {
	out := make(map[uuid.UUID]Role, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := tenantsdb.New(tx).ActiveRolesOf(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf("tenants: reading members' roles: %w", err)
	}
	for _, row := range rows {
		out[row.UserID] = Role(row.Role)
	}
	return out, nil
}

// HoldTeam keeps the team of the tenant of tx as it is until tx ends: it
// waits for a change to the team in progress (a removal, a new role) to
// commit, and no change to the team can start until tx ends. tx must
// come from database.WithTenant.
//
// Call it before taking any other lock, and before reading roles with
// ActiveRoles, when something written in tx relies on those members
// staying on the team: assigning someone a list, for one. Without it, a
// removal committing between the read and the commit would leave behind
// what its OnMemberRemoved hooks were meant to take away. Team changes
// take the same lock first (exclusively), so the two cannot deadlock.
// A deleted tenant is ErrNotFound.
func HoldTeam(ctx context.Context, tx pgx.Tx) error {
	if _, err := tenantsdb.New(tx).ShareCurrentTenantLock(ctx); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("tenants: holding the team: %w", err)
	}
	return nil
}

// KindOf returns the kind of the tenant of tx, which must come from
// database.WithTenant. Background jobs use it, since they have no
// Membership; a tenant's kind never changes.
func KindOf(ctx context.Context, tx pgx.Tx) (Kind, error) {
	kind, err := tenantsdb.New(tx).CurrentTenantKind(ctx)
	if err != nil {
		return "", fmt.Errorf("tenants: reading the tenant's kind: %w", err)
	}
	return Kind(kind), nil
}

// LocationOf returns the clock of the tenant of tx, which must come from
// database.WithTenant or WithSystem: for background work and webhooks,
// which have no Membership.
func LocationOf(ctx context.Context, tx pgx.Tx) (*time.Location, error) {
	zone, err := tenantsdb.New(tx).CurrentTenantTimeZone(ctx)
	if err != nil {
		return nil, fmt.Errorf("tenants: reading the tenant's time zone: %w", err)
	}
	return Tenant{TimeZone: zone}.Location(), nil
}

// LocaleOf returns the language of the tenant of tx, "en" or "fr": the
// one language of every email Writ sends for it (decision 0093). tx must
// come from database.WithTenant or WithSystem, like LocationOf.
func LocaleOf(ctx context.Context, tx pgx.Tx) (string, error) {
	locale, err := tenantsdb.New(tx).CurrentTenantLocale(ctx)
	if err != nil {
		return "", fmt.Errorf("tenants: reading the tenant's language: %w", err)
	}
	return locale, nil
}

// TodayOf returns the day it is at now on the clock of the tenant of tx
// (Tenant.Today), for work that has no Membership, like LocationOf.
func TodayOf(ctx context.Context, tx pgx.Tx, now time.Time) (time.Time, error) {
	zone, err := tenantsdb.New(tx).CurrentTenantTimeZone(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("tenants: reading the tenant's time zone: %w", err)
	}
	return Tenant{TimeZone: zone}.Today(now), nil
}

// CurrentTenantName returns the name of the tenant of tx, which must come
// from database.WithTenant or WithSystem: for messages Writ sends on the
// tenant's behalf.
func CurrentTenantName(ctx context.Context, tx pgx.Tx) (string, error) {
	name, err := tenantsdb.New(tx).CurrentTenantName(ctx)
	if err != nil {
		return "", fmt.Errorf("tenants: reading the tenant's name: %w", err)
	}
	return name, nil
}
