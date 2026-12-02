package social

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// sendTimeout bounds one call to Meta from a worker.
const sendTimeout = 30 * time.Second

// ReplyArgs is the job that sends a reply. It names the tenant and the
// message, and nothing else.
type ReplyArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	MessageID uuid.UUID `json:"message_id"`
}

// Kind is the job's name.
func (ReplyArgs) Kind() string { return "social.reply" }

// InsertOpts allows a few attempts, for a worker that waits for its Meta
// settings: a reply still waiting when the person's window closes is
// marked so.
func (ReplyArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 10} }

// ReplyWorker sends replies, each at most once: one that a worker started
// sending and did not finish is marked failed (unknown), not sent again.
type ReplyWorker struct {
	river.WorkerDefaults[ReplyArgs]
	DB     DB
	Meta   Meta
	Sealer *Sealer
}

// Work sends the reply.
func (w *ReplyWorker) Work(ctx context.Context, job *river.Job[ReplyArgs]) error {
	if w.Meta == nil || w.Sealer == nil {
		return errNoMeta
	}
	a := job.Args
	var to Recipient
	var text string
	send := false
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		msg, err := q.GetMessageForUpdate(ctx, a.MessageID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		fail := func(f Failure) error {
			return q.MarkFailed(ctx, socialdb.MarkFailedParams{ID: msg.ID, Failure: (*string)(&f)})
		}
		switch MessageStatus(msg.Status) {
		case Queued:
		case Sending:
			// An earlier attempt stopped while sending.
			return fail(FailUnknown)
		default:
			return nil
		}
		thread, err := q.GetAnyThread(ctx, msg.ThreadID)
		if err != nil {
			return err
		}
		account, err := q.GetAccount(ctx, msg.AccountID)
		if err != nil {
			return err
		}
		if AccountStatus(account.Status) != Connected {
			return fail(FailDisconnected)
		}
		if !windowOpen(thread.LastInboundAt, time.Now()) {
			return fail(FailWindowClosed)
		}
		token, err := w.Sealer.Open(account.AccessToken, a.TenantID, Platform(account.Platform), account.ExternalID)
		if err != nil {
			return err
		}
		if err := q.MarkSending(ctx, msg.ID); err != nil {
			return err
		}
		to = Recipient{Platform: Platform(account.Platform), AccountID: account.ExternalID,
			ParticipantID: thread.ParticipantID, Token: token}
		if msg.Text != nil {
			text = *msg.Text
		}
		send = true
		return nil
	})
	if err != nil || !send {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	mid, sendErr := w.Meta.Send(callCtx, to, text)
	cancel()
	// What happened is recorded even if the worker is stopping.
	done := context.WithoutCancel(ctx)
	return database.WithSystem(done, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if sendErr == nil {
			return q.MarkSent(done, socialdb.MarkSentParams{ID: a.MessageID, ExternalID: mid})
		}
		f := FailUnknown
		if errors.Is(sendErr, ErrRejected) {
			f = FailRejected
		} else {
			slog.WarnContext(done, "social: a reply may not have been sent", "message_id", a.MessageID, "error", sendErr.Error())
		}
		return q.MarkFailed(done, socialdb.MarkFailedParams{ID: a.MessageID, Failure: (*string)(&f)})
	})
}

// ProfileArgs is the job that finds the name of someone who started a
// conversation.
type ProfileArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	ThreadID uuid.UUID `json:"thread_id"`
}

// Kind is the job's name.
func (ProfileArgs) Kind() string { return "social.profile" }

// InsertOpts allows few attempts: a name is nice to have.
func (ProfileArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 3} }

// ProfileWorker asks Meta for the names of people who write.
type ProfileWorker struct {
	river.WorkerDefaults[ProfileArgs]
	DB     DB
	Meta   Meta
	Sealer *Sealer
}

// Work asks for the name and records it.
func (w *ProfileWorker) Work(ctx context.Context, job *river.Job[ProfileArgs]) error {
	if w.Meta == nil || w.Sealer == nil {
		return nil
	}
	a := job.Args
	var of Recipient
	ask := false
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		thread, err := q.GetAnyThread(ctx, a.ThreadID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if thread.ParticipantName != nil || thread.DeletedAt != nil {
			return nil
		}
		account, err := q.GetAccount(ctx, thread.AccountID)
		if err != nil || AccountStatus(account.Status) != Connected {
			return err
		}
		token, err := w.Sealer.Open(account.AccessToken, a.TenantID, Platform(account.Platform), account.ExternalID)
		if err != nil {
			return err
		}
		of = Recipient{Platform: Platform(account.Platform), AccountID: account.ExternalID,
			ParticipantID: thread.ParticipantID, Token: token}
		ask = true
		return nil
	})
	if err != nil || !ask {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	name, err := w.Meta.Profile(callCtx, of)
	cancel()
	if errors.Is(err, ErrRejected) {
		return nil
	}
	if err != nil {
		return err
	}
	if name = cleanName(name); name == "" {
		return nil
	}
	return database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		return socialdb.New(tx).SetParticipantName(ctx, socialdb.SetParticipantNameParams{ID: a.ThreadID, Name: &name})
	})
}
