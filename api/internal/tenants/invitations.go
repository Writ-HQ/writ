package tenants

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

var (
	// ErrAlreadyMember means the person invited, or accepting, is already
	// on the team.
	ErrAlreadyMember = errors.New("tenants: already a member")
	// ErrReadOnly means the workspace's trial has ended, so it takes no
	// one new (decision 0064).
	ErrReadOnly = errors.New("tenants: the workspace is read-only")
	// ErrTooManyInvitations means the tenant has MaxPendingInvitations
	// pending already.
	ErrTooManyInvitations = errors.New("tenants: too many pending invitations")
)

const (
	// MaxPendingInvitations is the most pending invitations a tenant may
	// have at once.
	MaxPendingInvitations = 100
	// How long an invitation lasts.
	invitationLifetimeDays = 7
	// An invitation token is this many random bytes: 256 bits, too many
	// to guess.
	invitationTokenBytes = 32
	maxInvitationEmail   = 320
)

// Invitation is an invitation to join a tenant's team.
type Invitation struct {
	ID uuid.UUID
	// Email is personal data: never log it.
	Email     string
	Role      Role
	InvitedBy uuid.UUID
	Delivery  Delivery
	// EmailedAt is when Writ emailed the link; nil until then, and for a
	// link.
	EmailedAt *time.Time
	// EmailRejectedAt is when the mail provider refused the address for
	// good; nil otherwise.
	EmailRejectedAt *time.Time
	ExpiresAt       time.Time
	CreatedAt       time.Time
}

// Delivery is how an invited person gets the link.
type Delivery string

// The deliveries.
const (
	// DeliveryEmail is a link Writ emails, made by the job that sends it.
	DeliveryEmail Delivery = "email"
	// DeliveryLink is a token returned to the inviter, who sends it.
	DeliveryLink Delivery = "link"
)

// InvitationPreview is what a pending invitation offers, as the invited
// person sees it before accepting.
type InvitationPreview struct {
	TenantName string
	TenantKind Kind
	Role       Role
	ExpiresAt  time.Time
}

// Invite invites an email address to the team with a role, and returns the
// invitation and its token. The token is returned this once: only its
// hash is stored. m is the caller's resolved membership and must hold
// MemberManage; only an owner may invite an owner.
//
// With sendEmail on a server that sends email, the invitation is emailed
// instead: a job, queued in the same transaction, makes the link and sends
// it, and the token returned is "". The hash stored until then is of a
// token nobody has.
//
// Inviting an address with an open invitation replaces it, and the old
// token stops working. Inviting someone already on the team is
// ErrAlreadyMember. The invitation and its audit event are written in one
// transaction, with the team locked.
func (s *Service) Invite(ctx context.Context, user auth.User, m Membership, email string, role Role, sendEmail bool) (Invitation, string, error) {
	// Permission before validation.
	if !m.Role.Can(MemberManage) {
		return Invitation{}, "", ErrForbidden
	}
	email, err := validEmail(email)
	if err != nil {
		return Invitation{}, "", err
	}
	if err := validRole(role); err != nil {
		return Invitation{}, "", err
	}
	token, hash := newInvitationToken()
	delivery := DeliveryLink
	if sendEmail && s.opts.EmailInvitations {
		delivery, token = DeliveryEmail, ""
	}

	var created tenantsdb.Invitation
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		actor, err := lockTeam(ctx, q, m)
		if err != nil {
			return err
		}
		by := Role(actor.Role)
		if !mayInvite(by, role) {
			return ErrForbidden
		}

		// Row-level security shows only this team, so this finds members,
		// never someone elsewhere in Writ with the address.
		ids, err := auth.UsersWithEmail(ctx, tx, email)
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			n, err := q.CountActiveMembersAmong(ctx, ids)
			if err != nil {
				return err
			}
			if n > 0 {
				return ErrAlreadyMember
			}
		}

		replaced, err := q.RevokeOpenInvitationsTo(ctx, email)
		if err != nil {
			return err
		}
		var replacedIDs []uuid.UUID
		for _, r := range replaced {
			// Replacing an invitation to be an owner revokes it, which an
			// admin may not do. Returning the error rolls the revoke back.
			if !mayInvite(by, Role(r.Role)) {
				return ErrForbidden
			}
			replacedIDs = append(replacedIDs, r.ID)
		}
		pending, err := q.CountPendingInvitations(ctx)
		if err != nil {
			return err
		}
		if pending >= MaxPendingInvitations {
			return ErrTooManyInvitations
		}

		created, err = q.CreateInvitation(ctx, tenantsdb.CreateInvitationParams{
			TenantID: m.Tenant.ID, Email: email, Role: string(role), TokenHash: hash,
			InvitedBy: user.ID, Delivery: string(delivery), LifetimeDays: invitationLifetimeDays,
		})
		if err != nil {
			return err
		}
		if delivery == DeliveryEmail {
			if _, err := s.opts.Inserter.InsertTx(ctx, tx, InvitationEmailArgs{TenantID: m.Tenant.ID, InvitationID: created.ID}, nil); err != nil {
				return err
			}
		}
		// No address in the event: metadata holds no personal data.
		metadata := map[string]any{"role": role, "delivery": delivery}
		if len(replacedIDs) > 0 {
			metadata["replaced"] = replacedIDs
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "member.invited", EntityType: "invitation", EntityID: created.ID,
			Metadata: metadata,
		})
	})
	if err := teamError("inviting", err); err != nil {
		return Invitation{}, "", err
	}
	return toInvitation(created), token, nil
}

// ListInvitations returns one page of the tenant's pending invitations,
// oldest first, and the cursor for the next page ("" on the last page).
// m is the caller's resolved membership and must hold MemberManage.
func (s *Service) ListInvitations(ctx context.Context, user auth.User, m Membership, cursor string, limit int) ([]Invitation, string, error) {
	if !m.Role.Can(MemberManage) {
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

	var rows []tenantsdb.Invitation
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		rows, err = tenantsdb.New(tx).ListPendingInvitations(ctx, tenantsdb.ListPendingInvitationsParams{
			After: after, PageSize: int32(limit) + 1, //nolint:gosec // limit is at most MaxPageSize
		})
		return err
	})
	if err != nil {
		return nil, "", fmt.Errorf("tenants: listing invitations: %w", err)
	}

	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = encodeCursor(rows[limit-1].ID)
	}
	out := make([]Invitation, len(rows))
	for i, row := range rows {
		out[i] = toInvitation(row)
	}
	return out, next, nil
}

// RevokeInvitation revokes a pending invitation; its token stops working
// at once. m is the caller's resolved membership and must hold
// MemberManage; only an owner may revoke an invitation to be an owner.
func (s *Service) RevokeInvitation(ctx context.Context, user auth.User, m Membership, invitationID uuid.UUID) error {
	if !m.Role.Can(MemberManage) {
		return ErrForbidden
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		actor, err := lockTeam(ctx, q, m)
		if err != nil {
			return err
		}
		inv, err := q.GetPendingInvitationForUpdate(ctx, invitationID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if !mayInvite(Role(actor.Role), Role(inv.Role)) {
			return ErrForbidden
		}
		if _, err := q.RevokeInvitation(ctx, inv.ID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID,
			Action: "invitation.revoked", EntityType: "invitation", EntityID: inv.ID,
			Metadata: map[string]any{"role": inv.Role},
		})
	})
	return teamError("revoking an invitation", err)
}

// PreviewInvitation tells the invited person, signed in, what a pending
// invitation offers. It is ErrNotFound unless the token belongs to a
// pending invitation to the user's own verified address; the reasons are
// deliberately not told apart. A missing token is an *InvalidError.
func (s *Service) PreviewInvitation(ctx context.Context, user auth.User, token string) (InvitationPreview, error) {
	row, err := s.findInvitation(ctx, user, token)
	if err != nil {
		return InvitationPreview{}, err
	}
	return InvitationPreview{
		TenantName: row.TenantName, TenantKind: Kind(row.TenantKind),
		Role: Role(row.Invitation.Role), ExpiresAt: row.Invitation.ExpiresAt,
	}, nil
}

// AcceptInvitation joins the user to the tenant with the role the
// invitation offers, and uses the invitation up. The same rules as for
// PreviewInvitation decide between this and ErrNotFound. A member removed
// earlier comes back with the new role; someone already on the team is
// ErrAlreadyMember, and the invitation stays pending. The membership, the
// accepted invitation and the audit event are written in one transaction.
func (s *Service) AcceptInvitation(ctx context.Context, user auth.User, token string) (Membership, error) {
	found, err := s.findInvitation(ctx, user, token)
	if err != nil {
		return Membership{}, err
	}
	tenantID := found.Invitation.TenantID

	var out Membership
	// The invitation, just found under the invitee's row-level security,
	// is what entitles the user to act in this tenant: it stands in for
	// the membership check that WithTenant relies on. It is read again
	// under the tenant's lock before anything is written.
	err = database.WithTenant(ctx, s.db, tenantID, user.ID, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		if _, err := q.LockCurrentTenant(ctx); err != nil {
			return notFoundIfNoRows(err)
		}
		inv, err := q.GetPendingInvitationForUpdate(ctx, found.Invitation.ID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		role := Role(inv.Role)
		if readOnly, err := ReadOnlyNow(ctx, tx, time.Now()); err != nil || readOnly {
			if err == nil {
				err = ErrReadOnly
			}
			return err
		}

		var member tenantsdb.Membership
		rejoined := false
		existing, err := q.GetMembershipOfUserForUpdate(ctx, user.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			member, err = q.CreateMembership(ctx, tenantsdb.CreateMembershipParams{
				TenantID: tenantID, UserID: user.ID, Role: string(role), Status: "active",
			})
		case err != nil:
			return err
		case existing.DeletedAt != nil:
			rejoined = true
			member, err = q.RejoinMember(ctx, tenantsdb.RejoinMemberParams{ID: existing.ID, Role: string(role)})
		default:
			// Active, or suspended: either way already on the team.
			return ErrAlreadyMember
		}
		if err != nil {
			return err
		}

		n, err := q.MarkInvitationAccepted(ctx, tenantsdb.MarkInvitationAcceptedParams{
			ID: inv.ID, AcceptedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("accepted %d invitations, want 1", n)
		}
		tenant, err := q.GetTenant(ctx, tenantID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		err = audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, ActorUserID: user.ID,
			Action: "member.joined", EntityType: "membership", EntityID: member.ID,
			Metadata: map[string]any{"user_id": user.ID, "role": role, "invitation_id": inv.ID, "rejoined": rejoined},
		})
		if err != nil {
			return err
		}
		out = Membership{Tenant: fromRow(tenant), MemberID: member.ID, Role: role}
		return nil
	})
	if err := teamError("accepting an invitation", err); err != nil {
		return Membership{}, err
	}
	return out, nil
}

// findInvitation finds the pending invitation a token belongs to, as the
// invited person: inside WithUser, where row-level security shows only
// invitations to the user's own verified address.
func (s *Service) findInvitation(ctx context.Context, user auth.User, token string) (tenantsdb.FindInvitationForInviteeRow, error) {
	if token == "" {
		return tenantsdb.FindInvitationForInviteeRow{}, &InvalidError{Field: "token", Required: true, Message: "token is required."}
	}
	hash, ok := hashInvitationToken(token)
	// With no verified address there is nobody an invitation can be for.
	if !ok || user.Email == nil {
		return tenantsdb.FindInvitationForInviteeRow{}, ErrNotFound
	}
	var row tenantsdb.FindInvitationForInviteeRow
	err := database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		var err error
		row, err = tenantsdb.New(tx).FindInvitationForInvitee(ctx, tenantsdb.FindInvitationForInviteeParams{
			TokenHash: hash, Email: *user.Email,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return tenantsdb.FindInvitationForInviteeRow{}, ErrNotFound
	}
	if err != nil {
		return tenantsdb.FindInvitationForInviteeRow{}, fmt.Errorf("tenants: finding an invitation: %w", err)
	}
	return row, nil
}

// Invited reports whether the token is of an invitation to this address
// that can be accepted, to a team or to Writ itself (decision 0105), for someone who has no account yet (decision
// 0069). It does not say why not.
func (s *Service) Invited(ctx context.Context, token, email string) (bool, error) {
	hash, ok := hashInvitationToken(token)
	if !ok {
		return false, nil
	}
	var found tenantsdb.FindInvitationByTokenRow
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		found, err = tenantsdb.New(tx).FindInvitationByToken(ctx, hash)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.invitedToWrit(ctx, hash, email)
	}
	if err != nil {
		return false, fmt.Errorf("tenants: finding an invitation: %w", err)
	}
	invited := false
	err = database.WithSystem(ctx, s.db, found.TenantID, func(tx pgx.Tx) error {
		to, err := tenantsdb.New(tx).InvitationIsTo(ctx, tenantsdb.InvitationIsToParams{ID: found.InvitationID, Email: email})
		if err != nil || !to {
			return err
		}
		// A read-only workspace takes no one new.
		readOnly, err := ReadOnlyNow(ctx, tx, time.Now())
		invited = err == nil && !readOnly
		return err
	})
	if err != nil {
		return false, fmt.Errorf("tenants: reading an invitation: %w", err)
	}
	return invited, nil
}

// mayInvite reports whether a member with role by may send, replace or
// revoke an invitation to be role: it takes MemberManage, and only an
// owner invites an owner (decisions 0009 and 0010).
func mayInvite(by, role Role) bool {
	return by.Can(MemberManage) && (role != RoleOwner || by == RoleOwner)
}

// newInvitationToken returns a new token, as it goes in the link, and the
// hash that is stored.
func newInvitationToken() (token string, hash []byte) {
	raw := make([]byte, invitationTokenBytes)
	// crypto/rand.Read never returns an error.
	_, _ = rand.Read(raw)
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(raw), sum[:]
}

// hashInvitationToken returns the stored hash for a token, or false when
// the string cannot be a token this service issued.
func hashInvitationToken(token string) ([]byte, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != invitationTokenBytes {
		return nil, false
	}
	sum := sha256.Sum256(raw)
	return sum[:], true
}

// validEmail checks an address to invite and returns it trimmed. It is
// deliberately loose, one @ with something on each side: the real check
// is that the identity provider verifies it before the invitation can be
// accepted.
func validEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return "", &InvalidError{Field: "email", Required: true, Message: "email is required."}
	}
	local, domain, found := strings.Cut(email, "@")
	if len(email) > maxInvitationEmail || !utf8.ValidString(email) || !found || local == "" || domain == "" ||
		strings.Contains(domain, "@") || strings.ContainsFunc(email, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", &InvalidError{Field: "email", Message: "email must be one address, with one @, of at most 320 characters."}
	}
	return email, nil
}

func toInvitation(row tenantsdb.Invitation) Invitation {
	return Invitation{
		ID: row.ID, Email: row.Email, Role: Role(row.Role), InvitedBy: row.InvitedBy,
		Delivery: Delivery(row.Delivery), EmailedAt: row.EmailedAt, EmailRejectedAt: row.EmailRejectedAt,
		ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt,
	}
}
