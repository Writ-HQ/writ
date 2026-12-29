package tenants

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/adminlog"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/tenants/tenantsdb"
)

// Invitations to Writ itself (decision 0105): a platform administrator
// invites an address to create an account and one workspace while sign-up
// is closed. The emailed link's token lets that address create the
// account; after that its verified address is enough, so there is nothing
// to accept. Creating a workspace uses the invitation up.

// WorkspaceInvitationLifetime is how long an invitation to Writ lasts.
const WorkspaceInvitationLifetime = 14 * 24 * time.Hour

// WorkspaceInvitationEmailArgs is the job that emails an invitation to
// Writ. It names the invitation and nothing else.
type WorkspaceInvitationEmailArgs struct {
	InvitationID uuid.UUID `json:"invitation_id"`
}

// Kind is the job's name.
func (WorkspaceInvitationEmailArgs) Kind() string { return "workspace_invitation.email" }

// InsertOpts allows eight tries, as for invitations to a team.
func (WorkspaceInvitationEmailArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 8}
}

// WorkspaceInvitation is an invitation to Writ.
type WorkspaceInvitation struct {
	ID uuid.UUID
	// Email is personal data: never log it.
	Email           string
	Language        string
	ExpiresAt       time.Time
	EmailedAt       *time.Time
	EmailRejectedAt *time.Time
	RevokedAt       *time.Time
	UsedAt          *time.Time
	// TenantID is the workspace it made; uuid.Nil without one.
	TenantID  uuid.UUID
	CreatedAt time.Time
}

func toWorkspaceInvitation(r tenantsdb.WorkspaceInvitation) WorkspaceInvitation {
	return WorkspaceInvitation{
		ID: r.ID, Email: r.Email, Language: r.Language, ExpiresAt: r.ExpiresAt, EmailedAt: r.EmailedAt,
		EmailRejectedAt: r.EmailRejectedAt, RevokedAt: r.RevokedAt, UsedAt: r.UsedAt, TenantID: r.TenantID.UUID, CreatedAt: r.CreatedAt,
	}
}

// PlatformInvitations lists invitations to Writ, newest first, from the
// one after `after` (uuid.Nil for the first page). tx must come from
// database.WithUser for a platform administrator; anyone else sees none.
func PlatformInvitations(ctx context.Context, tx pgx.Tx, after uuid.UUID, limit int) ([]WorkspaceInvitation, error) {
	rows, err := tenantsdb.New(tx).PlatformWorkspaceInvitations(ctx, tenantsdb.PlatformWorkspaceInvitationsParams{
		BeforeID: uuid.NullUUID{UUID: after, Valid: after != uuid.Nil}, RowLimit: int32(limit), //nolint:gosec // the handler caps the limit
	})
	if err != nil {
		return nil, fmt.Errorf("tenants: listing invitations to Writ: %w", err)
	}
	out := make([]WorkspaceInvitation, len(rows))
	for i, r := range rows {
		out[i] = toWorkspaceInvitation(r)
	}
	return out, nil
}

// InviteToWrit invites an address, replacing its open invitation, and
// queues the email in the same transaction. tx must come from
// database.WithUser for a platform administrator; row-level security
// refuses anyone else. An *InvalidError says what is wrong.
func InviteToWrit(ctx context.Context, tx pgx.Tx, inserter jobs.Inserter, email, language string) (WorkspaceInvitation, error) {
	email, err := validEmail(email)
	if err != nil {
		return WorkspaceInvitation{}, err
	}
	if language != "en" && language != "fr" {
		return WorkspaceInvitation{}, &InvalidError{Field: "language", Message: "language must be en or fr."}
	}
	q := tenantsdb.New(tx)
	if err := q.LockWorkspaceInvitations(ctx, email); err != nil {
		return WorkspaceInvitation{}, fmt.Errorf("tenants: inviting to Writ: %w", err)
	}
	replaced, err := q.ReplaceWorkspaceInvitation(ctx, email)
	if err != nil {
		return WorkspaceInvitation{}, fmt.Errorf("tenants: replacing an invitation to Writ: %w", err)
	}
	// The job makes the token that is emailed; nobody has this one.
	_, hash := newInvitationToken()
	row, err := q.InsertWorkspaceInvitation(ctx, tenantsdb.InsertWorkspaceInvitationParams{
		Email: email, Language: language, TokenHash: hash, ExpiresAt: time.Now().Add(WorkspaceInvitationLifetime),
	})
	if err != nil {
		return WorkspaceInvitation{}, fmt.Errorf("tenants: inviting to Writ: %w", err)
	}
	if err := adminlog.Record(ctx, tx, adminlog.Event{
		Action: adminlog.InvitationCreated, Target: adminlog.TargetInvitation, TargetID: row.ID,
		Metadata: map[string]any{"replaced": replaced > 0},
	}); err != nil {
		return WorkspaceInvitation{}, err
	}
	if _, err := inserter.InsertTx(ctx, tx, WorkspaceInvitationEmailArgs{InvitationID: row.ID}, nil); err != nil {
		return WorkspaceInvitation{}, fmt.Errorf("tenants: queueing an invitation to Writ: %w", err)
	}
	return toWorkspaceInvitation(row), nil
}

// RevokeInvitationToWrit takes back an open invitation, or returns
// ErrNotFound. tx as for InviteToWrit.
func RevokeInvitationToWrit(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	n, err := tenantsdb.New(tx).RevokeWorkspaceInvitation(ctx, id)
	if err != nil {
		return fmt.Errorf("tenants: revoking an invitation to Writ: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return adminlog.Record(ctx, tx, adminlog.Event{
		Action: adminlog.InvitationRevoked, Target: adminlog.TargetInvitation, TargetID: id,
	})
}

// invitedToWrit reports whether the token is of an open invitation to
// Writ, to this address.
func (s *Service) invitedToWrit(ctx context.Context, hash []byte, email string) (bool, error) {
	var is bool
	err := database.WithSystem(ctx, s.db, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		is, err = tenantsdb.New(tx).WorkspaceInvitationIsTo(ctx, tenantsdb.WorkspaceInvitationIsToParams{TokenHash: hash, Email: email})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("tenants: reading an invitation to Writ: %w", err)
	}
	return is, nil
}

// hasInvitationToWrit reports whether the user's verified address has an
// open invitation to Writ.
func (s *Service) hasInvitationToWrit(ctx context.Context, user auth.User) (bool, error) {
	if user.Email == nil {
		return false, nil
	}
	var has bool
	err := database.WithUser(ctx, s.db, user.ID, func(tx pgx.Tx) error {
		var err error
		has, err = tenantsdb.New(tx).HasWorkspaceInvitation(ctx)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("tenants: looking for an invitation to Writ: %w", err)
	}
	return has, nil
}

// WorkspaceInvitationEmail is what the email of an invitation to Writ
// says.
type WorkspaceInvitationEmail struct {
	// To is personal data: never log it.
	To        string
	Language  string
	ExpiresAt time.Time
	// Token goes in the link; it is the only copy.
	Token string
}

// inWorkspaceInvitation runs fn in a transaction that sees the invitation
// with this id only.
func inWorkspaceInvitation(ctx context.Context, db database.Beginner, id uuid.UUID, fn func(q *tenantsdb.Queries) error) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		q := tenantsdb.New(tx)
		if err := q.NameWorkspaceInvitation(ctx, id.String()); err != nil {
			return err
		}
		return fn(q)
	})
}

// IssueWorkspaceInvitationEmail gives an invitation that has not been
// emailed a new token, marks it as tried and returns what its email says;
// the caller sends it after. False means there is nothing to send: it is
// no longer open, or was tried already. As for a team's invitations, a
// missing email is better than a second one with another link; call
// ReleaseWorkspaceInvitationEmail when the provider says it did not go.
func IssueWorkspaceInvitationEmail(ctx context.Context, db database.Beginner, id uuid.UUID) (WorkspaceInvitationEmail, bool, error) {
	token, hash := newInvitationToken()
	var row tenantsdb.WorkspaceInvitation
	err := inWorkspaceInvitation(ctx, db, id, func(q *tenantsdb.Queries) error {
		var err error
		row, err = q.IssueWorkspaceInvitationEmail(ctx, tenantsdb.IssueWorkspaceInvitationEmailParams{ID: id, TokenHash: hash})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkspaceInvitationEmail{}, false, nil
	}
	if err != nil {
		return WorkspaceInvitationEmail{}, false, fmt.Errorf("tenants: issuing an invitation to Writ: %w", err)
	}
	return WorkspaceInvitationEmail{To: row.Email, Language: row.Language, ExpiresAt: row.ExpiresAt, Token: token}, true, nil
}

// MarkWorkspaceInvitationEmailed records that the provider took the email.
func MarkWorkspaceInvitationEmailed(ctx context.Context, db database.Beginner, id uuid.UUID) error {
	return inWorkspaceInvitation(ctx, db, id, func(q *tenantsdb.Queries) error { return q.MarkWorkspaceInvitationEmailed(ctx, id) })
}

// MarkWorkspaceInvitationRejected records that the provider refused the
// address for good.
func MarkWorkspaceInvitationRejected(ctx context.Context, db database.Beginner, id uuid.UUID) error {
	return inWorkspaceInvitation(ctx, db, id, func(q *tenantsdb.Queries) error { return q.MarkWorkspaceInvitationRejected(ctx, id) })
}

// ReleaseWorkspaceInvitationEmail lets the job try again, with a new
// token: the message did not go.
func ReleaseWorkspaceInvitationEmail(ctx context.Context, db database.Beginner, id uuid.UUID) error {
	return inWorkspaceInvitation(ctx, db, id, func(q *tenantsdb.Queries) error { return q.ReleaseWorkspaceInvitationEmail(ctx, id) })
}

// PurgeWorkspaceInvitations removes invitations to Writ that were used,
// revoked or expired before the time, for the purge tool.
func PurgeWorkspaceInvitations(ctx context.Context, tx pgx.Tx, before time.Time) (int64, error) {
	n, err := tenantsdb.New(tx).PurgeWorkspaceInvitations(ctx, before)
	if err != nil {
		return 0, fmt.Errorf("tenants: purging invitations to Writ: %w", err)
	}
	return n, nil
}
