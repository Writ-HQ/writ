package messaging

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
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Scheduled mailings (decision 0058). An owner or admin schedules a draft
// for a time; then a job checks it again and sends it as them, or returns
// it to draft saying why.

// ScheduleFailure says why a scheduled mailing was not sent.
type ScheduleFailure string

// The reasons.
const (
	// FailureNotAllowed: whoever scheduled it is no longer an owner or
	// admin of the tenant.
	FailureNotAllowed ScheduleFailure = "not_allowed"
	// FailureNoSettings: the tenant's mail settings are not set.
	FailureNoSettings ScheduleFailure = "no_settings"
	// FailureListGone: its list was deleted.
	FailureListGone ScheduleFailure = "list_gone"
	// FailureNoRecipients: no one in its audience can be emailed.
	FailureNoRecipients ScheduleFailure = "no_recipients"
	// FailureAudienceTooSmall: it has a subject test, and too few people
	// would get it (decision 0061).
	FailureAudienceTooSmall ScheduleFailure = "audience_too_small"
	// FailureReadOnly: the workspace's trial had ended (decision 0064).
	FailureReadOnly ScheduleFailure = "read_only"
)

// A mailing is scheduled at least ScheduleMinLead and at most
// ScheduleMaxAhead from now.
const (
	ScheduleMinLead  = time.Minute
	ScheduleMaxAhead = 365 * 24 * time.Hour
)

// Schedule sets a draft, or a scheduled mailing, to be sent at `at`. It
// is checked as sending is, apart from its audience, which is fixed when
// it goes out.
func (s *Service) Schedule(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, at time.Time) (Mailing, error) {
	if err := allowed(m, tenants.MailingSend); err != nil {
		return Mailing{}, err
	}
	if !s.mailOn {
		return Mailing{}, ErrMailOff
	}
	now := time.Now()
	if at.Before(now.Add(ScheduleMinLead)) || at.After(now.Add(ScheduleMaxAhead)) {
		return Mailing{}, invalid("send_at", "send_at must be at least a minute and at most 365 days from now.")
	}
	// The database keeps microseconds; the job compares the time it was
	// given with the mailing's, so both are the same.
	at = at.UTC().Truncate(time.Microsecond)
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if status := Status(row.Status); status != StatusDraft && status != StatusScheduled {
			return ErrNotDraft
		}
		if _, err := q.GetMailSettings(ctx); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNoSettings
			}
			return err
		}
		mailing := toMailing(row, nil)
		if mailing.EN == nil && mailing.FR == nil {
			return invalid("en", "Write the mailing in English, French or both before scheduling it.")
		}
		if err := liveList(ctx, tx, mailing.ListID); err != nil {
			return err
		}
		if row, err = q.ScheduleMailing(ctx, messagingdb.ScheduleMailingParams{ID: id, ScheduledAt: &at, ScheduledBy: nullUUID(user.ID)}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "mailing.scheduled", EntityType: "mailing",
			EntityID: id, Metadata: map[string]any{"scheduled_at": at},
		}); err != nil {
			return err
		}
		// A job moved to another time finds the mailing's time is no
		// longer its own, and does nothing.
		args := ScheduledSendArgs{TenantID: m.Tenant.ID, MailingID: id, UserID: user.ID, At: at}
		if _, err := s.inserter.InsertTx(ctx, tx, args, &river.InsertOpts{ScheduledAt: at}); err != nil {
			return fmt.Errorf("enqueueing the scheduled mailing: %w", err)
		}
		out = toMailing(row, nil)
		return nil
	})
	return out, wrap("scheduling a mailing", err)
}

// Unschedule returns a scheduled mailing to draft.
func (s *Service) Unschedule(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Mailing, error) {
	if err := allowed(m, tenants.MailingSend); err != nil {
		return Mailing{}, err
	}
	var out Mailing
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		switch Status(row.Status) {
		case StatusScheduled:
			if row, err = q.UnscheduleMailing(ctx, messagingdb.UnscheduleMailingParams{ID: id}); err != nil {
				return err
			}
			if err := recordUnscheduled(ctx, tx, m.Tenant.ID, user.ID, id, "unscheduled"); err != nil {
				return err
			}
		case StatusInReview:
			// Taken back before Writ reviewed it (decision 0067).
			if row, err = q.WithdrawReview(ctx, id); err != nil {
				return err
			}
			if err := audit.Record(ctx, tx, audit.Event{
				TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "mailing.review_withdrawn", EntityType: "mailing", EntityID: id,
			}); err != nil {
				return err
			}
		default:
			return ErrNotScheduled
		}
		out = toMailing(row, nil)
		return nil
	})
	return out, wrap("unscheduling a mailing", err)
}

// recordUnscheduled records that someone stopped a scheduled mailing:
// "unscheduled", "changed" or "deleted".
func recordUnscheduled(ctx context.Context, tx pgx.Tx, tenantID, userID, id uuid.UUID, how string) error {
	return audit.Record(ctx, tx, audit.Event{
		TenantID: tenantID, ActorUserID: userID, Action: "mailing.unscheduled", EntityType: "mailing",
		EntityID: id, Metadata: map[string]any{"reason": how},
	})
}

// ScheduledSendArgs is the job that sends a scheduled mailing at its
// time. At is the time it was scheduled for: a job whose mailing has
// since been moved, unscheduled or sent does nothing.
type ScheduledSendArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	MailingID uuid.UUID `json:"mailing_id"`
	UserID    uuid.UUID `json:"user_id"`
	At        time.Time `json:"at"`
}

// Kind is the job's name.
func (ScheduledSendArgs) Kind() string { return "mailing.scheduled_send" }

// InsertOpts allows several attempts, for a database that is briefly
// away; each checks the mailing again.
func (ScheduledSendArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 10} }

// ScheduledSendWorker starts a scheduled mailing when its time comes.
type ScheduledSendWorker struct {
	river.WorkerDefaults[ScheduledSendArgs]
	DB DB
	// Inserter enqueues the sending job. Nil uses the worker's own River
	// client.
	Inserter jobs.Inserter
}

// Work checks the mailing as sending at once does, with its scheduler's
// role as it is now, and starts sending it, or returns it to draft with
// the reason.
func (w *ScheduledSendWorker) Work(ctx context.Context, job *river.Job[ScheduledSendArgs]) error {
	a := job.Args
	return database.WithTenant(ctx, w.DB, a.TenantID, a.UserID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.GetMailingForUpdate(ctx, a.MailingID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if Status(row.Status) != StatusScheduled || row.ScheduledAt == nil || !row.ScheduledAt.Equal(a.At) || row.ScheduledBy.UUID != a.UserID {
			return nil
		}
		roles, err := tenants.ActiveRoles(ctx, tx, []uuid.UUID{a.UserID})
		if err != nil {
			return err
		}
		if role, ok := roles[a.UserID]; !ok || !role.Can(tenants.MailingSend) {
			return scheduleFailed(ctx, tx, a, FailureNotAllowed)
		}
		readOnly, err := tenants.ReadOnlyNow(ctx, tx, time.Now())
		if err != nil {
			return err
		}
		if readOnly {
			return scheduleFailed(ctx, tx, a, FailureReadOnly)
		}
		inserter, err := jobInserter(ctx, w.Inserter)
		if err != nil {
			return err
		}
		_, err = startSending(ctx, tx, inserter, a.TenantID, a.UserID, row, true)
		var invalidErr *InvalidError
		switch {
		case errors.Is(err, ErrNoSettings):
			return scheduleFailed(ctx, tx, a, FailureNoSettings)
		case errors.Is(err, ErrNoRecipients):
			return scheduleFailed(ctx, tx, a, FailureNoRecipients)
		case errors.Is(err, ErrAudienceTooSmall):
			return scheduleFailed(ctx, tx, a, FailureAudienceTooSmall)
		case errors.As(err, &invalidErr) && invalidErr.Field == "list_id":
			return scheduleFailed(ctx, tx, a, FailureListGone)
		}
		return err
	})
}

// scheduleFailed returns a scheduled mailing to draft, saying why, and
// records it. No one acted, so the audit event has no actor.
func scheduleFailed(ctx context.Context, tx pgx.Tx, a ScheduledSendArgs, why ScheduleFailure) error {
	reason := string(why)
	if _, err := messagingdb.New(tx).UnscheduleMailing(ctx, messagingdb.UnscheduleMailingParams{ID: a.MailingID, Failure: &reason}); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: a.TenantID, Action: "mailing.schedule_failed", EntityType: "mailing", EntityID: a.MailingID,
		Metadata: map[string]any{"reason": reason, "scheduled_by": a.UserID},
	})
}
