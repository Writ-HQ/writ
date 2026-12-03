package tenants

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// This file is the tenants module's side of emailed invitations: the job
// that Invite queues, and what its worker (in the messaging module, which
// sends email) asks of this module. The token is made by the job, just
// before the email goes, and never stored.

// InvitationEmailArgs is the job that emails an invitation's link. It
// names the tenant and the invitation, and nothing else.
type InvitationEmailArgs struct {
	TenantID     uuid.UUID `json:"tenant_id"`
	InvitationID uuid.UUID `json:"invitation_id"`
}

// Kind is the job's name.
func (InvitationEmailArgs) Kind() string { return "invitation.email" }

// InsertOpts tries for about a day; an invitation lasts a week.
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
	// InviterName is the display name of who invited them; "" if unknown.
	InviterName string
	// Token goes in the link; it is the only copy.
	Token string
}

// IssueInvitationEmail gives an emailed invitation that has not been sent
// a new token, and returns what its email says. False means there is
// nothing to send: it was accepted, revoked, replaced, has expired, was
// sent already, or is a link. It runs inside database.WithSystem for the
// invitation's tenant; the new token replaces any earlier one, so a link
// from an attempt that failed never works.
func IssueInvitationEmail(ctx context.Context, tx pgx.Tx, id uuid.UUID) (InvitationEmail, bool, error) {
	token, hash := newInvitationToken()
	row, err := tenantsdb.New(tx).IssueEmailedInvitation(ctx, tenantsdb.IssueEmailedInvitationParams{ID: id, TokenHash: hash})
	if errors.Is(err, pgx.ErrNoRows) {
		return InvitationEmail{}, false, nil
	}
	if err != nil {
		return InvitationEmail{}, false, err
	}
	people, err := auth.People(ctx, tx, []uuid.UUID{row.InvitedBy})
	if err != nil {
		return InvitationEmail{}, false, err
	}
	return InvitationEmail{
		ID: row.ID, To: row.Email, Role: Role(row.Role), TenantName: row.TenantName, Language: row.DefaultLocale,
		InviterName: people[row.InvitedBy].DisplayName, Token: token,
	}, true, nil
}

// MarkInvitationEmailed records that the email went, inside
// database.WithSystem for the invitation's tenant.
func MarkInvitationEmailed(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return tenantsdb.New(tx).MarkInvitationEmailed(ctx, id)
}
