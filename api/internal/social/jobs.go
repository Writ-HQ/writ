package social

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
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
	var use tokenUse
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
		use = tokenUse{accountID: account.ID, connectedAt: account.ConnectedAt}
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
	retry := false
	err = database.WithSystem(done, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if sendErr == nil {
			if err := use.worked(done, tx); err != nil {
				return err
			}
			return q.MarkSent(done, socialdb.MarkSentParams{ID: a.MessageID, ExternalID: mid})
		}
		if errors.Is(sendErr, ErrThrottled) && job.Attempt < job.MaxAttempts {
			// Meta sent nothing: queue it again, for River to try later.
			retry = true
			return q.RequeueReply(done, a.MessageID)
		}
		f := failureFor(sendErr)
		if f == FailUnknown {
			slog.WarnContext(done, "social: a reply may not have been sent", "message_id", a.MessageID, "error", sendErr.Error())
		} else if errors.Is(sendErr, ErrNeedsReconnect) {
			slog.WarnContext(done, "social: an account must be connected again", "message_id", a.MessageID, "error", sendErr.Error())
			if err := use.refused(done, tx, a.TenantID); err != nil {
				return err
			}
		}
		return q.MarkFailed(done, socialdb.MarkFailedParams{ID: a.MessageID, Failure: (*string)(&f)})
	})
	if err == nil && retry {
		return sendErr
	}
	return err
}

// tokenUse is the account whose token a worker read, and when that token
// was connected. Meta's answer is about that token, so it changes nothing
// on an account connected again (with a new token) since.
type tokenUse struct {
	accountID   uuid.UUID
	connectedAt time.Time
}

// refused records that Meta no longer accepts the token: it marks the
// account, and the accounts sharing its token (a Page and its Instagram
// accounts), as needing to be connected again, keeping the first time,
// and audits each newly marked one (as the system).
func (u tokenUse) refused(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	marked, err := socialdb.New(tx).MarkNeedsReconnect(ctx, socialdb.MarkNeedsReconnectParams{
		ID: u.accountID, ConnectedAt: u.connectedAt,
	})
	if err != nil {
		return err
	}
	for _, id := range marked {
		if err := audit.Record(ctx, tx, audit.Event{
			TenantID: tenantID, Action: "social_account.needs_reconnect", EntityType: "social_account", EntityID: id,
		}); err != nil {
			return err
		}
	}
	return nil
}

// worked records that Meta accepted the token: a mark on the account, and
// on the accounts sharing its token, is cleared.
func (u tokenUse) worked(ctx context.Context, tx pgx.Tx) error {
	return socialdb.New(tx).ClearNeedsReconnect(ctx, socialdb.ClearNeedsReconnectParams{
		ID: u.accountID, ConnectedAt: u.connectedAt,
	})
}

// failureFor is why Meta did not take a reply or post: the 24 hours had
// passed, Meta refused it (or kept asking Writ to slow down), or it is
// not known whether it went.
func failureFor(err error) Failure {
	switch {
	case errors.Is(err, ErrWindowClosed):
		return FailWindowClosed
	case errors.Is(err, ErrRejected), errors.Is(err, ErrThrottled):
		return FailRejected
	}
	return FailUnknown
}

// UnsubscribeArgs is the job that stops Meta's webhook for a disconnected
// account's Page. It names the tenant and the account, and nothing else.
type UnsubscribeArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	AccountID uuid.UUID `json:"account_id"`
}

// Kind is the job's name.
func (UnsubscribeArgs) Kind() string { return "social.unsubscribe" }

// InsertOpts allows a few attempts.
func (UnsubscribeArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 5} }

// UnsubscribeWorker unsubscribes a Page from Meta's webhook once no
// tenant has it, or an Instagram account linked to it, connected. Meta
// then stops sending its messages to Writ, which would drop them anyway.
type UnsubscribeWorker struct {
	river.WorkerDefaults[UnsubscribeArgs]
	DB   DB
	Meta Meta
}

// Work unsubscribes the Page, if nothing connected uses it.
func (w *UnsubscribeWorker) Work(ctx context.Context, job *river.Job[UnsubscribeArgs]) error {
	if w.Meta == nil {
		return errNoMeta
	}
	a := job.Args
	var pageID string
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		account, err := socialdb.New(tx).GetAccount(ctx, a.AccountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || AccountStatus(account.Status) == Connected {
			// Connected again since: its Page stays subscribed.
			return err
		}
		switch {
		case Platform(account.Platform) == Facebook:
			pageID = account.ExternalID
		case account.LinkedPageID != nil:
			pageID = *account.LinkedPageID
		}
		return nil
	})
	if err != nil || pageID == "" {
		return err
	}
	var inUse bool
	err = database.WithSystem(ctx, w.DB, uuid.Nil, func(tx pgx.Tx) error {
		var err error
		inUse, err = socialdb.New(tx).PageInUse(ctx, pageID)
		return err
	})
	if err != nil || inUse {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	err = w.Meta.Unsubscribe(callCtx, pageID)
	cancel()
	if errors.Is(err, ErrRejected) {
		// Removed from Meta's side already, or the app's access to the
		// Page is gone: nothing more to do.
		slog.WarnContext(ctx, "social: Meta refused to unsubscribe a Page", "account_id", a.AccountID, "error", err.Error())
		return nil
	}
	return err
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
	var use tokenUse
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
		use = tokenUse{accountID: account.ID, connectedAt: account.ConnectedAt}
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
	if errors.Is(err, ErrNeedsReconnect) {
		return database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
			return use.refused(ctx, tx, a.TenantID)
		})
	}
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
