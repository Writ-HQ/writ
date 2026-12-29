// Package adminlog records what platform administrators do in
// platform_audit_log, the append-only, platform-wide record this module
// owns (decision 0076). Other modules do not write to the table; they
// call Record in the transaction that makes the change. It imports no
// other module, so any module may use it.
package adminlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/adminlog/adminlogdb"
)

// Target is what an action was done to.
type Target string

// The targets the table accepts.
const (
	TargetTenant  Target = "tenant"
	TargetUser    Target = "user"
	TargetMailing Target = "mailing"
	// TargetJob is a background job. Its id is River's number, not a
	// uuid, so an event about a job has no TargetID: the job's id goes in
	// Metadata as job_id.
	TargetJob Target = "job"
	// TargetError is a group of errors in error tracking (decision 0080).
	TargetError Target = "error"
	// TargetInvitation is an invitation to Writ itself (decision 0105).
	TargetInvitation Target = "invitation"
)

// Action is what an administrator did, as "entity.verb". The web app
// words each one; a test there reads this list.
type Action string

// The actions recorded.
const (
	AccountLocked         Action = "account.locked"
	AccountUnlocked       Action = "account.unlocked"
	WorkspaceBillingSet   Action = "workspace.billing_set"
	WorkspaceSuspended    Action = "workspace.suspended"
	WorkspaceUnsuspended  Action = "workspace.unsuspended"
	AccountClosed         Action = "account.closed"
	AccountAccessReport   Action = "account.access_report"
	MailingReviewApproved Action = "mailing.review_approved"
	MailingReviewRefused  Action = "mailing.review_refused"
	JobRetried            Action = "job.retried"
	JobCancelled          Action = "job.cancelled"
	ErrorResolved         Action = "error.resolved"
	ErrorIgnored          Action = "error.ignored"
	ErrorReopened         Action = "error.reopened"
	InvitationCreated     Action = "invitation.created"
	InvitationRevoked     Action = "invitation.revoked"
)

var actionPattern = regexp.MustCompile(`^[a-z_]+\.[a-z_]+$`)

// MaxReason is the longest reason the table keeps.
const MaxReason = 500

// Event is one platform administrator's action. The actor is always the
// caller of the transaction (app.user_id).
type Event struct {
	// Action names what happened.
	Action Action
	// Target and TargetID identify what it happened to.
	Target   Target
	TargetID uuid.UUID
	// TenantID is the workspace it concerns, if any.
	TenantID uuid.UUID
	// Reason is the administrator's own words, if any.
	Reason string
	// Metadata says what changed, never personal data.
	Metadata map[string]any
}

// Record writes the event inside tx, which must come from
// database.WithUser for a platform administrator: row-level security
// refuses anyone else. Recording in the caller's transaction means the
// event and the change commit or roll back together.
func Record(ctx context.Context, tx pgx.Tx, e Event) error {
	if !actionPattern.MatchString(string(e.Action)) {
		return errors.New("adminlog: an event needs an action")
	}
	switch e.Target {
	case TargetTenant, TargetUser, TargetMailing, TargetError, TargetInvitation:
		if e.TargetID == uuid.Nil {
			return errors.New("adminlog: an event needs a target")
		}
	case TargetJob:
		if e.TargetID != uuid.Nil || e.Metadata["job_id"] == nil {
			return errors.New("adminlog: an event about a job names it in metadata, as job_id")
		}
	default:
		return fmt.Errorf("adminlog: unknown target %q", e.Target)
	}
	metadata := json.RawMessage(`{}`)
	if len(e.Metadata) > 0 {
		encoded, err := json.Marshal(e.Metadata)
		if err != nil {
			return fmt.Errorf("adminlog: encoding the metadata: %w", err)
		}
		metadata = encoded
	}
	var reason *string
	if r := []rune(e.Reason); len(r) > 0 {
		if len(r) > MaxReason {
			r = r[:MaxReason]
		}
		s := string(r)
		reason = &s
	}
	_, err := adminlogdb.New(tx).InsertPlatformEvent(ctx, adminlogdb.InsertPlatformEventParams{
		Action:     string(e.Action),
		TargetType: string(e.Target),
		TargetID:   uuid.NullUUID{UUID: e.TargetID, Valid: e.TargetID != uuid.Nil},
		TenantID:   uuid.NullUUID{UUID: e.TenantID, Valid: e.TenantID != uuid.Nil},
		Reason:     reason,
		Metadata:   metadata,
	})
	if err != nil {
		return fmt.Errorf("adminlog: recording %s: %w", e.Action, err)
	}
	return nil
}

// Entry is one recorded event.
type Entry struct {
	ID        uuid.UUID
	ActorID   uuid.UUID
	Action    string
	Target    Target
	TargetID  uuid.UUID // uuid.Nil for a job
	TenantID  uuid.UUID // uuid.Nil when none
	Reason    string
	Metadata  map[string]any
	CreatedAt time.Time
}

// List returns up to limit entries, newest first, older than the entry
// after when it is not uuid.Nil. tx must come from database.WithUser;
// anyone but a platform administrator sees none.
func List(ctx context.Context, tx pgx.Tx, after uuid.UUID, limit int) ([]Entry, error) {
	params := adminlogdb.ListPlatformEventsParams{
		BeforeID: uuid.NullUUID{UUID: after, Valid: after != uuid.Nil},
		RowLimit: int32(limit), //nolint:gosec // callers bound the page size
	}
	rows, err := adminlogdb.New(tx).ListPlatformEvents(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("adminlog: listing: %w", err)
	}
	out := make([]Entry, len(rows))
	for i, r := range rows {
		e := Entry{
			ID: r.ID, ActorID: r.ActorUserID, Action: r.Action, Target: Target(r.TargetType),
			TargetID: r.TargetID.UUID, TenantID: r.TenantID.UUID, CreatedAt: r.CreatedAt,
		}
		if r.Reason != nil {
			e.Reason = *r.Reason
		}
		if err := json.Unmarshal(r.Metadata, &e.Metadata); err != nil {
			return nil, fmt.Errorf("adminlog: reading metadata: %w", err)
		}
		out[i] = e
	}
	return out, nil
}
