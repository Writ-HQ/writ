package social

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// CommentReplyArgs is the job that sends a public reply to a comment. It
// names the tenant and the reply, and nothing else.
type CommentReplyArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	CommentID uuid.UUID `json:"comment_id"`
}

// Kind is the job's name.
func (CommentReplyArgs) Kind() string { return "social.comment_reply" }

// InsertOpts allows a few attempts, for Meta asking Writ to slow down.
func (CommentReplyArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 10} }

// CommentReplyWorker sends replies to comments, each at most once: one a
// worker started sending and did not finish is marked failed (unknown),
// not sent again, as for messages (ReplyWorker).
type CommentReplyWorker struct {
	river.WorkerDefaults[CommentReplyArgs]
	DB     DB
	Meta   Meta
	Sealer *Sealer
}

// Work sends the reply.
func (w *CommentReplyWorker) Work(ctx context.Context, job *river.Job[CommentReplyArgs]) error {
	if w.Meta == nil || w.Sealer == nil {
		return errNoMeta
	}
	a := job.Args
	var on CommentTarget
	var text string
	var use tokenUse
	send := false
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		reply, err := q.GetCommentForUpdate(ctx, a.CommentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		fail := func(f Failure) error {
			return q.MarkCommentFailed(ctx, socialdb.MarkCommentFailedParams{ID: reply.ID, Failure: (*string)(&f)})
		}
		switch MessageStatus(reply.Status) {
		case Queued:
		case Sending:
			// An earlier attempt stopped while sending.
			return fail(FailUnknown)
		default:
			return nil
		}
		if !reply.ReplyTo.Valid {
			return fail(FailRejected)
		}
		target, err := q.GetCommentForUpdate(ctx, reply.ReplyTo.UUID)
		if err != nil {
			return err
		}
		account, err := q.GetAccount(ctx, reply.AccountID)
		if err != nil {
			return err
		}
		use = tokenUse{accountID: account.ID, connectedAt: account.ConnectedAt}
		if AccountStatus(account.Status) != Connected {
			return fail(FailDisconnected)
		}
		if target.RemovedAt != nil || target.ExternalID == nil {
			// Removed since the reply was written: Meta would refuse it.
			return fail(FailRejected)
		}
		token, err := w.Sealer.Open(account.AccessToken, a.TenantID, Platform(account.Platform), account.ExternalID)
		if err != nil {
			return err
		}
		if err := q.MarkCommentSending(ctx, reply.ID); err != nil {
			return err
		}
		on = CommentTarget{Platform: Platform(account.Platform), AccountID: account.ExternalID,
			CommentID: *target.ExternalID, Token: token}
		if reply.Text != nil {
			text = *reply.Text
		}
		send = true
		return nil
	})
	if err != nil || !send {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	id, sendErr := w.Meta.ReplyComment(callCtx, on, text)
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
			return q.MarkCommentSent(done, socialdb.MarkCommentSentParams{ID: a.CommentID, ExternalID: id})
		}
		if errors.Is(sendErr, ErrThrottled) && job.Attempt < job.MaxAttempts {
			// Meta sent nothing: queue it again, for River to try later.
			retry = true
			return q.RequeueCommentReply(done, a.CommentID)
		}
		f := commentFailure(sendErr)
		if f == FailUnknown {
			slog.WarnContext(done, "social: a reply to a comment may not have been sent", "comment_id", a.CommentID,
				"error", sendErr.Error())
		} else if errors.Is(sendErr, ErrNeedsReconnect) {
			slog.WarnContext(done, "social: an account must be connected again", "comment_id", a.CommentID,
				"error", sendErr.Error())
			if err := use.refused(done, tx, a.TenantID); err != nil {
				return err
			}
		}
		return q.MarkCommentFailed(done, socialdb.MarkCommentFailedParams{ID: a.CommentID, Failure: (*string)(&f)})
	})
	if err == nil && retry {
		return sendErr
	}
	return err
}

// commentFailure is why Meta did not take a reply or a change to a
// comment: refused (or kept asking Writ to slow down), or not known.
// Comments have no 24-hour window.
func commentFailure(err error) Failure {
	if errors.Is(err, ErrRejected) || errors.Is(err, ErrThrottled) {
		return FailRejected
	}
	return FailUnknown
}

// ModerateArgs is the job that hides, shows or deletes a comment on Meta.
// It names the tenant and the comment, and nothing else; what to do is
// the comment's moderation, read when the job runs.
type ModerateArgs struct {
	TenantID  uuid.UUID `json:"tenant_id"`
	CommentID uuid.UUID `json:"comment_id"`
}

// Kind is the job's name.
func (ModerateArgs) Kind() string { return "social.moderate_comment" }

// InsertOpts allows a few attempts: hiding, showing and deleting may be
// repeated, so an answer that was lost is simply asked again.
func (ModerateArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 5} }

// ModerateWorker hides, shows or deletes comments on Meta.
type ModerateWorker struct {
	river.WorkerDefaults[ModerateArgs]
	DB     DB
	Meta   Meta
	Sealer *Sealer
}

// Work does what the comment's moderation asks, if anything.
func (w *ModerateWorker) Work(ctx context.Context, job *river.Job[ModerateArgs]) error {
	if w.Meta == nil || w.Sealer == nil {
		return errNoMeta
	}
	a := job.Args
	var on CommentTarget
	var action Moderation
	var use tokenUse
	act := false
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		c, err := q.GetCommentForUpdate(ctx, a.CommentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if c.Moderation == nil || c.ExternalID == nil {
			return nil // done by an earlier job, or removed since
		}
		action = Moderation(*c.Moderation)
		account, err := q.GetAccount(ctx, c.AccountID)
		if err != nil {
			return err
		}
		if AccountStatus(account.Status) != Connected {
			f := string(FailDisconnected)
			return q.FailModeration(ctx, socialdb.FailModerationParams{ID: c.ID, Failure: &f, Moderation: string(action)})
		}
		token, err := w.Sealer.Open(account.AccessToken, a.TenantID, Platform(account.Platform), account.ExternalID)
		if err != nil {
			return err
		}
		use = tokenUse{accountID: account.ID, connectedAt: account.ConnectedAt}
		on = CommentTarget{Platform: Platform(account.Platform), AccountID: account.ExternalID,
			CommentID: *c.ExternalID, Token: token}
		act = true
		return nil
	})
	if err != nil || !act {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	var callErr error
	if action == Delete {
		callErr = w.Meta.DeleteComment(callCtx, on)
	} else {
		callErr = w.Meta.HideComment(callCtx, on, action == Hide)
	}
	cancel()
	done := context.WithoutCancel(ctx)
	if callErr != nil && !errors.Is(callErr, ErrRejected) && job.Attempt < job.MaxAttempts {
		// Throttled, or not known whether it was done: doing it again
		// does no harm, so River tries again later.
		return callErr
	}
	return database.WithSystem(done, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if callErr == nil {
			if err := use.worked(done, tx); err != nil {
				return err
			}
			_, err := q.FinishModeration(done, socialdb.FinishModerationParams{ID: a.CommentID, Moderation: string(action)})
			return err
		}
		f := commentFailure(callErr)
		slog.WarnContext(done, "social: a comment was not changed", "comment_id", a.CommentID, "action", string(action),
			"error", callErr.Error())
		if errors.Is(callErr, ErrNeedsReconnect) {
			if err := use.refused(done, tx, a.TenantID); err != nil {
				return err
			}
		}
		fs := string(f)
		return q.FailModeration(done, socialdb.FailModerationParams{ID: a.CommentID, Failure: &fs, Moderation: string(action)})
	})
}
