package tenants

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// ErrNotPlatformAdmin means the caller is not, or is no longer, a
// platform administrator whose account is not locked.
var ErrNotPlatformAdmin = errors.New("tenants: only a platform administrator may do this")

// AccountWorkspace is a live workspace an account is on, as the admin
// panel shows it (decision 0077).
type AccountWorkspace struct {
	Workspace WorkspaceName
	MemberID  uuid.UUID
	Role      Role
	// Status is active, invited or suspended.
	Status string
	// SoleOwner: its only active owner, so the account cannot be closed.
	SoleOwner bool
	JoinedAt  time.Time
}

// PlatformAccountWorkspaces lists the live workspaces the account is on,
// oldest membership first. tx must come from database.WithUser for a
// platform administrator; the database refuses anyone else (SQLSTATE
// 42501).
func PlatformAccountWorkspaces(ctx context.Context, tx pgx.Tx, userID uuid.UUID) ([]AccountWorkspace, error) {
	rows, err := tenantsdb.New(tx).PlatformAccountWorkspaces(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing an account's workspaces: %w", err)
	}
	out := make([]AccountWorkspace, len(rows))
	for i, r := range rows {
		out[i] = AccountWorkspace{
			Workspace: WorkspaceName{ID: r.TenantID, Name: r.Name, Kind: Kind(r.Kind)},
			MemberID:  r.MemberID, Role: Role(r.Role), Status: r.Status, SoleOwner: r.SoleOwner, JoinedAt: r.JoinedAt,
		}
	}
	return out, nil
}

// AccountCreation is a workspace an account created.
type AccountCreation struct {
	Workspace WorkspaceName
	Trial     bool
	CreatedAt time.Time
}

// PlatformAccountCreations lists the workspaces the account created,
// oldest first. tx as for PlatformAccountWorkspaces.
func PlatformAccountCreations(ctx context.Context, tx pgx.Tx, userID uuid.UUID) ([]AccountCreation, error) {
	rows, err := tenantsdb.New(tx).PlatformAccountCreations(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("tenants: listing the workspaces an account created: %w", err)
	}
	out := make([]AccountCreation, len(rows))
	for i, r := range rows {
		out[i] = AccountCreation{
			Workspace: WorkspaceName{ID: r.TenantID, Name: r.Name, Kind: Kind(r.Kind)}, Trial: r.Trial, CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}

// RemoveClosingAccount takes userID off the tenant's team, whatever their
// membership's status, because a platform administrator (admin) is
// closing their account (decision 0077). It is a removal like any other:
// with the team locked, the removal hooks run and the invitations they
// sent are revoked, and member.removed is recorded in the tenant's audit
// log, by admin. ErrLastOwner while they are its only active owner. A
// tenant that is gone or that they are not on changes nothing.
//
// admin need not be a member: the database is asked again, in the same
// transaction, whether they are a platform administrator.
func (s *Service) RemoveClosingAccount(ctx context.Context, admin auth.User, tenantID, userID uuid.UUID) error {
	if !admin.PlatformAdmin {
		return ErrNotPlatformAdmin
	}
	err := database.WithTenant(ctx, s.db, tenantID, admin.ID, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		ok, err := q.IsPlatformAdmin(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotPlatformAdmin
		}
		if _, err := q.LockCurrentTenant(ctx); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		members, err := q.ClosingMembershipsForUpdate(ctx, userID)
		if err != nil || len(members) == 0 {
			return err
		}
		for _, m := range members {
			if Role(m.Role) == RoleOwner && m.Status == "active" {
				if err := requireAnotherOwner(ctx, q); err != nil {
					return err
				}
			}
			if _, err := q.RemoveMember(ctx, m.ID); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: tenantID, ActorUserID: admin.ID,
				Action: "member.removed", EntityType: "membership", EntityID: m.ID,
				Metadata: map[string]any{"user_id": userID, "role": m.Role, "left": false, "account_closed": true},
			}); err != nil {
				return err
			}
		}
		for _, hook := range s.removedHooks {
			if err := hook(ctx, tx, userID); err != nil {
				return err
			}
		}
		return revokeInvitationsBy(ctx, tx, q, tenantID, admin.ID, userID, "", "inviter_removed")
	})
	switch {
	case err == nil, errors.Is(err, ErrLastOwner), errors.Is(err, ErrNotPlatformAdmin):
		return err
	default:
		return fmt.Errorf("tenants: removing a closing account: %w", err)
	}
}
