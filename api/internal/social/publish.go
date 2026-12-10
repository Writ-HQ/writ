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
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is the job that publishes an approved post (decisions 0025
// and 0034).
//
// A post is published at most once. The one call that publishes
// (Meta.Publish) is made only after the post is marked publishing in a
// transaction that has committed; a post found still publishing (a worker
// stopped mid-call) is marked failed (unknown), never published again.
//
// Instagram publishes in two steps. Prepare makes a media container
// (nothing is published), and its id is kept on the post (container_id);
// once Meta says the container is ready, the post is marked publishing
// and Publish publishes that container. Every step before the mark may be
// repeated: a retry finds the container kept and goes on with it, and a
// container made twice (a worker stopped before keeping it) is never
// published and expires. Any change to the post, or a new approval,
// forgets the container.

// PublishArgs is the job that publishes a post, at the time it was
// scheduled for. It names the tenant, the post and the approval, and
// nothing else.
type PublishArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
	PostID   uuid.UUID `json:"post_id"`
	// ApprovedAt names the approval that queued the job. A post changed
	// and approved again has a new one, so the old job does nothing.
	ApprovedAt time.Time `json:"approved_at"`
}

// Kind is the job's name.
func (PublishArgs) Kind() string { return "social.publish" }

// InsertOpts allows a few attempts, for a worker that waits for its Meta
// settings.
func (PublishArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 10} }

// PublishWorker publishes posts, each at most once.
type PublishWorker struct {
	river.WorkerDefaults[PublishArgs]
	DB     DB
	Meta   Meta
	Sealer *Sealer
	// Files gives Meta short-lived links to a post's pictures. Without
	// it, a post with pictures waits (and finally fails).
	Files files.Store
}

const (
	// earlyBy is how far ahead of its time a post may be published, for
	// clocks that differ a little.
	earlyBy = 5 * time.Second
	// containerPoll is how long to wait before asking again whether an
	// Instagram container is ready: Meta asks for once a minute.
	containerPoll = time.Minute
	// containerPatience is how long a container may stay in progress
	// before the post fails. Meta suggests asking for no more than five
	// minutes; a picture takes seconds.
	containerPatience = 10 * time.Minute
)

// step is what a run of the job does next.
type step int

const (
	stepNothing step = iota
	// stepPublish: the post is marked publishing; publish it.
	stepPublish
	// stepPrepare: make an Instagram container.
	stepPrepare
	// stepCheck: ask whether the kept container is ready.
	stepCheck
)

// publishing is what a run read about the post and its account.
type publishing struct {
	step        step
	target      PostTarget
	post        OutgoingPost
	approver    uuid.UUID
	use         tokenUse
	containerAt time.Time
}

// Work publishes the post, if it is still scheduled for now under the
// approval that queued the job. A post changed, deleted or approved again
// since is left alone, or to the job its new approval queued.
func (w *PublishWorker) Work(ctx context.Context, job *river.Job[PublishArgs]) error {
	if w.Meta == nil || w.Sealer == nil {
		return errNoMeta
	}
	a := job.Args
	last := job.Attempt >= job.MaxAttempts
	p, early, err := w.read(ctx, a)
	if err != nil {
		return err
	}
	if early > 0 {
		return river.JobSnooze(early)
	}
	switch p.step {
	case stepNothing:
		return nil
	case stepPublish:
		return w.publish(ctx, a, p, last)
	case stepPrepare:
		callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
		container, err := w.Meta.Prepare(callCtx, p.target, p.post)
		cancel()
		if err != nil {
			return w.notPublished(ctx, a, p, err, last)
		}
		kept, err := w.whileScheduled(ctx, a, func(_ pgx.Tx, q *socialdb.Queries, post socialdb.SocialPost) error {
			if post.ContainerID != nil {
				// Another run kept one first: this one is never published.
				return errSuperseded
			}
			return q.SetPostContainer(ctx, socialdb.SetPostContainerParams{ID: a.PostID, ContainerID: &container})
		})
		if err != nil || !kept {
			return err
		}
		p.post.Container, p.containerAt = container, time.Now()
	}
	return w.check(ctx, a, p, last)
}

// errSuperseded: the post moved on while Meta was being asked.
var errSuperseded = errors.New("social: the post changed meanwhile")

// read reads the post and its account under lock, and decides the step.
// A Facebook post is marked publishing here, after the links to its
// pictures are made, so a failure to make them leaves it scheduled.
func (w *PublishWorker) read(ctx context.Context, a PublishArgs) (publishing, time.Duration, error) {
	var p publishing
	var early time.Duration
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		post, err := q.GetPostForUpdate(ctx, a.PostID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if post.ApprovedAt == nil || !post.ApprovedAt.Equal(a.ApprovedAt) {
			return nil
		}
		p.approver = post.ApprovedBy.UUID
		switch PostStatus(post.Status) {
		case PostStatusScheduled:
		case PostStatusPublishing:
			// An earlier attempt stopped while publishing.
			return failPost(ctx, tx, a, p.approver, FailUnknown)
		default:
			return nil
		}
		if post.ScheduledFor != nil && post.ScheduledFor.After(time.Now().Add(earlyBy)) {
			// Run early, by a clock that differs: try again on time.
			early = time.Until(*post.ScheduledFor)
			return nil
		}
		readOnly, err := tenants.ReadOnlyNow(ctx, tx, time.Now())
		if err != nil {
			return err
		}
		if readOnly {
			return failPost(ctx, tx, a, p.approver, FailReadOnly)
		}
		account, err := q.GetAccount(ctx, post.AccountID)
		if err != nil {
			return err
		}
		p.use = tokenUse{accountID: account.ID, connectedAt: account.ConnectedAt}
		if AccountStatus(account.Status) != Connected {
			return failPost(ctx, tx, a, p.approver, FailDisconnected)
		}
		token, err := w.Sealer.Open(account.AccessToken, a.TenantID, Platform(account.Platform), account.ExternalID)
		if err != nil {
			return err
		}
		p.target = PostTarget{Platform: Platform(account.Platform), AccountID: account.ExternalID, Token: token}
		p.post = OutgoingPost{Text: post.Text}
		if post.Link != nil {
			p.post.Link = *post.Link
		}
		if p.target.Platform == Instagram && post.ContainerID != nil {
			p.step, p.post.Container, p.containerAt = stepCheck, *post.ContainerID, *post.ContainerAt
			return nil
		}
		pics, err := postPictures(ctx, q, []uuid.UUID{post.ID})
		if err != nil {
			return err
		}
		if p.post.Pictures, err = w.links(ctx, pics[post.ID]); err != nil {
			return err
		}
		if p.target.Platform == Instagram {
			p.step = stepPrepare
			return nil
		}
		p.step = stepPublish
		return q.MarkPostPublishing(ctx, post.ID)
	})
	return p, early, err
}

// links makes the short-lived links Meta fetches the pictures from.
func (w *PublishWorker) links(ctx context.Context, pics []PostPicture) ([]OutgoingPicture, error) {
	if len(pics) == 0 {
		return nil, nil
	}
	if w.Files == nil {
		return nil, errNoFiles
	}
	out := make([]OutgoingPicture, len(pics))
	for i, pic := range pics {
		link, err := w.Files.DownloadURL(ctx, pic.fileKey, "", PictureLinkLifetime)
		if err != nil {
			return nil, err
		}
		out[i] = OutgoingPicture{URL: link}
		if pic.AltText != nil {
			out[i].AltText = *pic.AltText
		}
	}
	return out, nil
}

// check asks whether the Instagram container is ready, and publishes it
// if so.
func (w *PublishWorker) check(ctx context.Context, a PublishArgs, p publishing, last bool) error {
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	state, err := w.Meta.ContainerStatus(callCtx, p.target, p.post.Container)
	cancel()
	if err != nil {
		return w.notPublished(ctx, a, p, err, last)
	}
	switch state {
	case ContainerFinished:
	case ContainerInProgress:
		if time.Since(p.containerAt) < containerPatience {
			return river.JobSnooze(containerPoll)
		}
		return w.failScheduled(ctx, a, p, FailRejected)
	case ContainerExpired:
		// Unpublished for 24 hours (a job held up that long): make another.
		_, err := w.whileScheduled(ctx, a, func(_ pgx.Tx, q *socialdb.Queries, post socialdb.SocialPost) error {
			if post.ContainerID == nil || *post.ContainerID != p.post.Container {
				return errSuperseded
			}
			return q.SetPostContainer(ctx, socialdb.SetPostContainerParams{ID: a.PostID})
		})
		if err != nil {
			return err
		}
		return river.JobSnooze(0)
	case ContainerPublished:
		// Writ marks a post publishing before publishing its container,
		// so this is not Writ's doing, or not known: never publish again.
		slog.WarnContext(ctx, "social: an Instagram container was already published", "post_id", a.PostID)
		return w.failScheduled(ctx, a, p, FailUnknown)
	default: // ContainerError: Meta could not use the pictures.
		return w.failScheduled(ctx, a, p, FailRejected)
	}
	marked, err := w.whileScheduled(ctx, a, func(_ pgx.Tx, q *socialdb.Queries, post socialdb.SocialPost) error {
		if post.ContainerID == nil || *post.ContainerID != p.post.Container {
			return errSuperseded
		}
		return q.MarkPostPublishing(ctx, a.PostID)
	})
	if err != nil || !marked {
		return err
	}
	return w.publish(ctx, a, p, last)
}

// publish makes the one call that publishes, for a post marked
// publishing, and records what happened.
func (w *PublishWorker) publish(ctx context.Context, a PublishArgs, p publishing, last bool) error {
	callCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	id, pubErr := w.Meta.Publish(callCtx, p.target, p.post)
	cancel()
	// What happened is recorded even if the worker is stopping.
	done := context.WithoutCancel(ctx)
	retry := false
	err := database.WithSystem(done, w.DB, a.TenantID, func(tx pgx.Tx) error {
		if pubErr != nil {
			if errors.Is(pubErr, ErrThrottled) && !last {
				// Meta published nothing: put it back, for River to try
				// later. An Instagram container is kept, and asked about
				// again.
				retry = true
				return socialdb.New(tx).RequeuePost(done, a.PostID)
			}
			f := FailUnknown
			if errors.Is(pubErr, ErrRejected) || errors.Is(pubErr, ErrThrottled) {
				f = FailRejected
			}
			if f == FailUnknown {
				slog.WarnContext(done, "social: a post may not have been published", "post_id", a.PostID, "error", pubErr.Error())
			} else if errors.Is(pubErr, ErrNeedsReconnect) {
				slog.WarnContext(done, "social: an account must be connected again", "post_id", a.PostID, "error", pubErr.Error())
				if err := p.use.refused(done, tx, a.TenantID); err != nil {
					return err
				}
			}
			return failPost(done, tx, a, p.approver, f)
		}
		if err := p.use.worked(done, tx); err != nil {
			return err
		}
		if err := socialdb.New(tx).MarkPostPublished(done, socialdb.MarkPostPublishedParams{ID: a.PostID, ExternalID: &id}); err != nil {
			return err
		}
		return audit.Record(done, tx, audit.Event{
			TenantID: a.TenantID, ActorUserID: p.approver, Action: "social_post.published", EntityType: "social_post", EntityID: a.PostID,
		})
	})
	if err == nil && retry {
		return pubErr
	}
	return err
}

// notPublished handles an error from a step before publishing, when
// nothing was published: Meta's refusal fails the post; anything else is
// tried again, until the last attempt fails it.
func (w *PublishWorker) notPublished(ctx context.Context, a PublishArgs, p publishing, stepErr error, last bool) error {
	rejected := errors.Is(stepErr, ErrRejected)
	if !rejected && !last {
		return stepErr
	}
	if errors.Is(stepErr, ErrNeedsReconnect) {
		slog.WarnContext(ctx, "social: an account must be connected again", "post_id", a.PostID, "error", stepErr.Error())
	} else {
		slog.WarnContext(ctx, "social: Meta did not take a post", "post_id", a.PostID, "error", stepErr.Error())
	}
	done := context.WithoutCancel(ctx)
	_, err := w.whileScheduled(done, a, func(tx pgx.Tx, _ *socialdb.Queries, _ socialdb.SocialPost) error {
		if errors.Is(stepErr, ErrNeedsReconnect) {
			if err := p.use.refused(done, tx, a.TenantID); err != nil {
				return err
			}
		}
		return nil
	}, FailRejected)
	return err
}

// failScheduled fails a post still scheduled under the job's approval.
func (w *PublishWorker) failScheduled(ctx context.Context, a PublishArgs, _ publishing, f Failure) error {
	_, err := w.whileScheduled(context.WithoutCancel(ctx), a, func(pgx.Tx, *socialdb.Queries, socialdb.SocialPost) error { return nil }, f)
	return err
}

// whileScheduled locks the post and runs fn if it is still scheduled
// under the job's approval, then fails it with fail, if given. It says
// whether fn ran and committed; errSuperseded from fn is not an error,
// but nothing is recorded.
func (w *PublishWorker) whileScheduled(ctx context.Context, a PublishArgs,
	fn func(pgx.Tx, *socialdb.Queries, socialdb.SocialPost) error, fail ...Failure) (bool, error) {
	ran := false
	err := database.WithSystem(ctx, w.DB, a.TenantID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		post, err := q.GetPostForUpdate(ctx, a.PostID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if post.ApprovedAt == nil || !post.ApprovedAt.Equal(a.ApprovedAt) || PostStatus(post.Status) != PostStatusScheduled {
			return nil
		}
		if err := fn(tx, q, post); err != nil {
			return err
		}
		for _, f := range fail {
			if err := failPost(ctx, tx, a, post.ApprovedBy.UUID, f); err != nil {
				return err
			}
		}
		ran = true
		return nil
	})
	if errors.Is(err, errSuperseded) {
		return false, nil
	}
	return ran, err
}

func failPost(ctx context.Context, tx pgx.Tx, a PublishArgs, approver uuid.UUID, f Failure) error {
	if err := socialdb.New(tx).MarkPostFailed(ctx, socialdb.MarkPostFailedParams{ID: a.PostID, Failure: (*string)(&f)}); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{
		TenantID: a.TenantID, ActorUserID: approver, Action: "social_post.failed", EntityType: "social_post", EntityID: a.PostID,
		Metadata: map[string]any{"failure": f},
	})
}
