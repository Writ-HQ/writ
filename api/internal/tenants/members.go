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

// ErrLastOwner means the change would leave the tenant with no active
// owner, so it is refused. A tenant always keeps at least one.
var ErrLastOwner = errors.New("tenants: a tenant must keep at least one owner")

// Member is one person on a tenant's team.
type Member struct {
	// ID is the membership's id, not the user's.
	ID     uuid.UUID
	UserID uuid.UUID
	// DisplayName and Email are personal data: never log them. Email is
	// nil until the identity provider has supplied a verified address.
	DisplayName string
	Email       *string
	Role        Role
	// CreatedAt is when they joined.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ListMembers returns one page of the tenant's active members, in the
// order they joined, and the cursor for the next page ("" on the last
// page). m is the caller's resolved membership and must hold MemberRead.
// limit of 0 means DefaultPageSize.
func (s *Service) ListMembers(ctx context.Context, user auth.User, m Membership, cursor string, limit int) ([]Member, string, error) {
	if !m.Role.Can(MemberRead) {
		return nil, "", ErrForbidden
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = DefaultPageSize
	}
	limit = min(limit, MaxPageSize)

	var (
		rows   []tenantsdb.Membership
		people map[uuid.UUID]auth.Person
		next   string
	)
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		// One more than asked for, to learn whether there is a next page.
		rows, err = tenantsdb.New(tx).ListActiveMembers(ctx, tenantsdb.ListActiveMembersParams{
			After: after, PageSize: int32(limit) + 1, //nolint:gosec // limit is at most MaxPageSize
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = encodeCursor(rows[limit-1].ID)
		}
		ids := make([]uuid.UUID, len(rows))
		for i, row := range rows {
			ids[i] = row.UserID
		}
		people, err = auth.People(ctx, tx, ids)
		return err
	})
	if err != nil {
		return nil, "", fmt.Errorf("tenants: listing members: %w", err)
	}

	out := make([]Member, len(rows))
	for i, row := range rows {
		out[i] = toMember(row, people[row.UserID])
	}
	return out, next, nil
}

// ChangeRole gives a member a new role. m is the caller's resolved
// membership and must hold MemberManage.
//
// Owners may give anyone any role. Admins may change the roles of admins,
// staff and volunteers, but may not change an owner's role or make anyone
// an owner. The last owner keeps their role (ErrLastOwner). The change and
// its audit event are written in one transaction; giving a member the
// role they already have writes nothing.
func (s *Service) ChangeRole(ctx context.Context, user auth.User, m Membership, memberID uuid.UUID, role Role) (Member, error) {
	// Permission before validation, as for tenants.
	if !m.Role.Can(MemberManage) {
		return Member{}, ErrForbidden
	}
	if err := validRole(role); err != nil {
		return Member{}, err
	}

	var out Member
	err := s.changeTeam(ctx, user, m, memberID, func(tx pgx.Tx, q *tenantsdb.Queries, actor, target tenantsdb.Membership) error {
		by, from := Role(actor.Role), Role(target.Role)
		if !by.Can(MemberManage) || (by != RoleOwner && (from == RoleOwner || role == RoleOwner)) {
			return ErrForbidden
		}
		updated := target
		if from != role {
			if from == RoleOwner {
				if err := requireAnotherOwner(ctx, q); err != nil {
					return err
				}
			}
			var err error
			updated, err = q.SetMemberRole(ctx, tenantsdb.SetMemberRoleParams{ID: target.ID, Role: string(role)})
			if err != nil {
				return err
			}
			// Ids and roles only: no names or addresses.
			err = audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID,
				Action: "member.role_changed", EntityType: "membership", EntityID: target.ID,
				Metadata: map[string]any{"user_id": target.UserID, "from": from, "to": role},
			})
			if err != nil {
				return err
			}
			if err := revokeInvitationsBy(ctx, tx, q, m.Tenant.ID, user.ID, target.UserID, role, "inviter_role_changed"); err != nil {
				return err
			}
		}
		people, err := auth.People(ctx, tx, []uuid.UUID{target.UserID})
		if err != nil {
			return err
		}
		out = toMember(updated, people[target.UserID])
		return nil
	})
	if err != nil {
		return Member{}, err
	}
	return out, nil
}

// RemoveMember takes a member off the team. Their next request to the
// tenant is 404. m is the caller's resolved membership.
//
// Removing yourself is leaving, which any member may do. Removing anyone
// else takes MemberManage, and only an owner may remove an owner. The last
// owner can neither leave nor be removed (ErrLastOwner). The removal and
// its audit event are written in one transaction.
func (s *Service) RemoveMember(ctx context.Context, user auth.User, m Membership, memberID uuid.UUID) error {
	leaving := memberID == m.MemberID
	if !leaving && !m.Role.Can(MemberManage) {
		return ErrForbidden
	}

	return s.changeTeam(ctx, user, m, memberID, func(tx pgx.Tx, q *tenantsdb.Queries, actor, target tenantsdb.Membership) error {
		by, role := Role(actor.Role), Role(target.Role)
		if !leaving && (!by.Can(MemberManage) || (role == RoleOwner && by != RoleOwner)) {
			return ErrForbidden
		}
		if role == RoleOwner {
			if err := requireAnotherOwner(ctx, q); err != nil {
				return err
			}
		}
		n, err := q.RemoveMember(ctx, target.ID)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("removed %d memberships, want 1", n)
		}
		for _, hook := range s.removedHooks {
			if err := hook(ctx, tx, target.UserID); err != nil {
				return err
			}
		}
		if err := revokeInvitationsBy(ctx, tx, q, m.Tenant.ID, user.ID, target.UserID, "", "inviter_removed"); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "member.removed", EntityType: "membership", EntityID: target.ID,
			Metadata: map[string]any{"user_id": target.UserID, "role": role, "left": leaving},
		})
	})
}

// revokeInvitationsBy revokes the pending invitations that userID sent and
// may no longer send, now that their role is now ("" once they are off
// the team): all of them, or, for an owner who became an admin, those to
// be an owner. Each gets an invitation.revoked audit event, by actorID,
// with the reason. Revoking rather than leaving them open means nobody
// joins on the word of someone who could not invite them today, and the
// email job, which checks the inviter again, finds nothing to send. The
// caller holds the team's lock.
func revokeInvitationsBy(ctx context.Context, tx pgx.Tx, q *tenantsdb.Queries, tenantID, actorID, userID uuid.UUID, now Role, reason string) error {
	ownerOnly := false
	switch {
	case now == "" || !now.Can(MemberManage):
	case !mayInvite(now, RoleOwner):
		ownerOnly = true
	default:
		return nil
	}
	revoked, err := q.RevokePendingInvitationsBy(ctx, tenantsdb.RevokePendingInvitationsByParams{InvitedBy: userID, OwnerOnly: ownerOnly})
	if err != nil {
		return err
	}
	for _, r := range revoked {
		err := audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, ActorUserID: actorID,
			Action: "invitation.revoked", EntityType: "invitation", EntityID: r.ID,
			Metadata: map[string]any{"role": r.Role, "reason": reason},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// changeTeam runs fn, a change to the team, inside the tenant with the
// team locked: it takes the tenant's lock, then reads and locks both the
// caller's membership (actor) and the one being changed (target), which
// are the same row when the caller changes themselves.
//
// fn decides with the roles read here, not the ones from the start of the
// request: under the lock they cannot change until the transaction ends.
// A tenant that has been deleted, a caller who is no longer a member, or
// a target that is not an active member of this tenant is ErrNotFound.
func (s *Service) changeTeam(ctx context.Context, user auth.User, m Membership, memberID uuid.UUID,
	fn func(tx pgx.Tx, q *tenantsdb.Queries, actor, target tenantsdb.Membership) error) error {
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		actor, err := lockTeam(ctx, q, m)
		if err != nil {
			return err
		}
		target := actor
		if memberID != actor.ID {
			if target, err = q.GetActiveMemberForUpdate(ctx, memberID); err != nil {
				return notFoundIfNoRows(err)
			}
		}
		return fn(tx, q, actor, target)
	})
	return teamError("changing the team", err)
}

// lockTeam takes the tenant's lock and returns the caller's membership,
// read and locked under it. Every change to a team, invitations included,
// starts here and decides with the role it returns. A tenant that has been
// deleted, or a caller who is no longer an active member, is ErrNotFound.
func lockTeam(ctx context.Context, q *tenantsdb.Queries, m Membership) (tenantsdb.Membership, error) {
	if _, err := q.LockCurrentTenant(ctx); err != nil {
		return tenantsdb.Membership{}, notFoundIfNoRows(err)
	}
	actor, err := q.GetActiveMemberForUpdate(ctx, m.MemberID)
	if err != nil {
		return tenantsdb.Membership{}, notFoundIfNoRows(err)
	}
	return actor, nil
}

// teamError passes the errors callers act on through unchanged and wraps
// anything else as a failure while doing what.
func teamError(what string, err error) error {
	switch {
	case err == nil,
		errors.Is(err, ErrNotFound), errors.Is(err, ErrForbidden), errors.Is(err, ErrLastOwner),
		errors.Is(err, ErrAlreadyMember), errors.Is(err, ErrTooManyInvitations):
		return err
	default:
		return fmt.Errorf("tenants: %s: %w", what, err)
	}
}

// requireAnotherOwner returns ErrLastOwner unless the tenant has an active
// owner besides the one about to stop being one. The caller holds the
// tenant's lock.
func requireAnotherOwner(ctx context.Context, q *tenantsdb.Queries) error {
	owners, err := q.CountActiveOwners(ctx)
	if err != nil {
		return err
	}
	if owners < 2 {
		return ErrLastOwner
	}
	return nil
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func validRole(role Role) error {
	if role == "" {
		return &InvalidError{Field: "role", Required: true, Message: "role is required."}
	}
	if _, ok := rolePermissions[role]; !ok {
		return &InvalidError{Field: "role", Message: "role must be owner, admin, staff or volunteer."}
	}
	return nil
}

func toMember(row tenantsdb.Membership, p auth.Person) Member {
	return Member{
		ID: row.ID, UserID: row.UserID, DisplayName: p.DisplayName, Email: p.Email,
		Role: Role(row.Role), CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
