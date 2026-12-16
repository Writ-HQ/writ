package tenants

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// This file is the tenants module's side of emailed invitations: the job
// that Invite queues, and what its worker (in the messaging module, which
// sends email) asks of this module. The token is made by the job, just
// before the email goes, and never stored. Each invitation is emailed at
// most once: a missing email is better than a second one with another
// link (decision 0010, update of 2026-12-04).

// InvitationEmailArgs is the job that emails an invitation's link. It
// names the tenant and the invitation, and nothing else.
type InvitationEmailArgs struct {
	TenantID     uuid.UUID `json:"tenant_id"`
	InvitationID uuid.UUID `json:"invitation_id"`
}

// Kind is the job's name.
func (InvitationEmailArgs) Kind() string { return "invitation.email" }

// InsertOpts allows eight tries. River's default retry policy waits
// attempt⁴ seconds (with up to 10% jitter) after each failure: 1 s, 16 s,
// 81 s, about 4 and 10 minutes, 22 and 40 minutes. The eighth try comes
// about an hour and 20 minutes after the first; if the provider is still
// down then, the Team page shows the invitation as not emailed and the
// inviter sends it again.
func (InvitationEmailArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// InvitationEmail is what an invitation email says.
type InvitationEmail struct {
	ID uuid.UUID
	// To is personal data: never log it.
	To         string
	Role       Role
	TenantName string
	// Language is the tenant's default language, "en" or "fr": the email
	// is in both, this one first.
	Language string
	// InviterID is who invited them, still allowed to: the invitation
	// goes from their own mailbox when they have one (decision 0086).
	InviterID uuid.UUID
	// InviterName is the display name of who invited them; "" if unknown.
	InviterName string
	// ExpiresAt is when the link stops working, and Location the tenant's
	// time zone, in which the email gives the date.
	ExpiresAt time.Time
	Location  *time.Location
	// Token goes in the link; it is the only copy.
	Token string
}

// IssueInvitationEmail gives an emailed invitation that has not been sent
// a new token, marks it as being sent, and returns what its email says.
// It runs inside database.WithSystem for the invitation's tenant, and the
// caller sends the email after that transaction commits.
//
// False means there is nothing to send: the tenant was deleted; the
// invitation was accepted, revoked, replaced, has expired, is a link, or
// was sent, refused or tried already. A job tried again after an attempt
// that may have gone therefore sends nothing (at most once); call
// ReleaseInvitationEmail when the provider says the message did not go.
//
// The inviter is checked again: if they are no longer an active member
// who may invite to that role (only owners invite owners), the invitation
// is revoked, with an audit event, and nothing is sent.
func IssueInvitationEmail(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (InvitationEmail, bool, error) {
	// Waits for a team change in progress, which may revoke this
	// invitation, and holds the team as it is until the mark commits. A
	// deleted tenant is ErrNotFound.
	if err := HoldTeam(ctx, tx); err != nil {
		if errors.Is(err, ErrNotFound) {
			return InvitationEmail{}, false, nil
		}
		return InvitationEmail{}, false, err
	}
	token, hash := newInvitationToken()
	q := tenantsdb.New(tx)
	row, err := q.IssueEmailedInvitation(ctx, tenantsdb.IssueEmailedInvitationParams{ID: id, TokenHash: hash})
	if errors.Is(err, pgx.ErrNoRows) {
		return InvitationEmail{}, false, nil
	}
	if err != nil {
		return InvitationEmail{}, false, fmt.Errorf("tenants: issuing an invitation email: %w", err)
	}
	roles, err := ActiveRoles(ctx, tx, []uuid.UUID{row.InvitedBy})
	if err != nil {
		return InvitationEmail{}, false, err
	}
	by, member := roles[row.InvitedBy]
	if !member || !mayInvite(by, Role(row.Role)) {
		if _, err := q.RevokeInvitation(ctx, row.ID); err != nil {
			return InvitationEmail{}, false, fmt.Errorf("tenants: revoking an invitation: %w", err)
		}
		err := audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "invitation.revoked", EntityType: "invitation", EntityID: row.ID,
			Metadata: map[string]any{"role": row.Role, "reason": "inviter_not_allowed"},
		})
		return InvitationEmail{}, false, err
	}
	people, err := auth.People(ctx, tx, []uuid.UUID{row.InvitedBy})
	if err != nil {
		return InvitationEmail{}, false, err
	}
	return InvitationEmail{
		ID: row.ID, To: row.Email, Role: Role(row.Role), TenantName: row.TenantName, Language: row.DefaultLocale,
		InviterID: row.InvitedBy, InviterName: people[row.InvitedBy].DisplayName, ExpiresAt: row.ExpiresAt,
		Location: Tenant{ID: tenantID, TimeZone: row.TimeZone}.Location(), Token: token,
	}, true, nil
}

// MarkInvitationEmailed records that the provider took the email, and
// audits the send (invitation.emailed, ids and role only), in one
// transaction: database.WithSystem for the invitation's tenant.
func MarkInvitationEmailed(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) error {
	row, err := tenantsdb.New(tx).MarkInvitationEmailed(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tenants: marking an invitation emailed: %w", err)
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, Action: "invitation.emailed", EntityType: "invitation", EntityID: row.ID,
		Metadata: map[string]any{"role": row.Role, "invited_by": row.InvitedBy},
	})
}

// MarkInvitationEmailRejected records that the provider refused the
// address for good, with an audit event (invitation.email_rejected), in
// database.WithSystem for the invitation's tenant. The job does not try
// it again, and the Team page offers no "Send again".
func MarkInvitationEmailRejected(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) error {
	row, err := tenantsdb.New(tx).MarkInvitationEmailRejected(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tenants: marking an invitation email rejected: %w", err)
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, Action: "invitation.email_rejected", EntityType: "invitation", EntityID: row.ID,
		Metadata: map[string]any{"role": row.Role, "invited_by": row.InvitedBy},
	})
}

// ReleaseInvitationEmail undoes IssueInvitationEmail's mark after the
// provider said the message did not go, so that the job, tried again,
// issues a new token and sends it; the token that did not go never works.
// It runs in database.WithSystem for the invitation's tenant.
func ReleaseInvitationEmail(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if _, err := tenantsdb.New(tx).ReleaseInvitationEmail(ctx, id); err != nil {
		return fmt.Errorf("tenants: releasing an invitation email: %w", err)
	}
	return nil
}
