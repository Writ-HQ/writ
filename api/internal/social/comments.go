package social

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Comment threads (decision 0035): one person's comments on one post,
// with the Page's or account's public replies, in the inbox beside
// conversations. Replies, hiding and deleting go to Meta in the
// background (comment_jobs.go).

// ListComments returns one page of a comment thread, newest first.
func (s *Service) ListComments(ctx context.Context, user auth.User, m tenants.Membership, threadID uuid.UUID, cursor string, limit int) ([]Comment, string, error) {
	if err := allowed(m, tenants.InboxRead); err != nil {
		return nil, "", err
	}
	after, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	limit = pageSize(limit)
	var out []Comment
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if err := requireKind(ctx, q, threadID, Comments); err != nil {
			return err
		}
		if after.Valid {
			ok, err := q.CommentInThread(ctx, socialdb.CommentInThreadParams{ID: after.UUID, ThreadID: threadID})
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		rows, err := q.ListComments(ctx, socialdb.ListCommentsParams{
			ThreadID: threadID, After: after, PageSize: int32(limit + 1), //nolint:gosec // at most MaxPageSize+1
		})
		if err != nil {
			return err
		}
		out, err = toComments(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing comments", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeCursor(out[limit-1].ID)
	}
	return out, next, nil
}

// theirComment returns, locked, a comment by the person in a comment
// thread of the tenant, with the thread's account. field names the
// request's field for a comment that is not one.
func theirComment(ctx context.Context, q *socialdb.Queries, threadID, commentID uuid.UUID, field string) (socialdb.SocialComment, socialdb.SocialAccount, error) {
	thread, err := q.GetThreadForUpdate(ctx, threadID)
	if err != nil {
		return socialdb.SocialComment{}, socialdb.SocialAccount{}, notFoundIfNoRows(err)
	}
	if ThreadKind(thread.Kind) != Comments {
		return socialdb.SocialComment{}, socialdb.SocialAccount{}, ErrNotFound
	}
	c, err := q.GetCommentForUpdate(ctx, commentID)
	if err != nil || c.ThreadID != threadID {
		if field == "" {
			return socialdb.SocialComment{}, socialdb.SocialAccount{}, ErrNotFound
		}
		return socialdb.SocialComment{}, socialdb.SocialAccount{}, invalid(field, field+" is not a comment in this thread.")
	}
	if Direction(c.Direction) != In {
		if field == "" {
			return socialdb.SocialComment{}, socialdb.SocialAccount{},
				invalid("comment_id", "Only the person's comments can be hidden or deleted.")
		}
		return socialdb.SocialComment{}, socialdb.SocialAccount{}, invalid(field, field+" must be one of the person's comments.")
	}
	if c.RemovedAt != nil {
		return socialdb.SocialComment{}, socialdb.SocialAccount{}, ErrCommentUnavailable
	}
	account, err := q.GetAccount(ctx, thread.AccountID)
	if err != nil {
		return socialdb.SocialComment{}, socialdb.SocialAccount{}, err
	}
	if AccountStatus(account.Status) != Connected {
		return socialdb.SocialComment{}, socialdb.SocialAccount{}, ErrDisconnected
	}
	return c, account, nil
}

// ReplyComment queues a public reply to one of the person's comments,
// sent in the background at most once (CommentReplyWorker).
func (s *Service) ReplyComment(ctx context.Context, user auth.User, m tenants.Membership, threadID, replyTo uuid.UUID, text string) (Comment, error) {
	if err := allowed(m, tenants.InboxReply); err != nil {
		return Comment{}, err
	}
	if !s.metaOn() {
		return Comment{}, ErrOff
	}
	if err := checkReply(text); err != nil {
		return Comment{}, err
	}
	var out Comment
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		target, account, err := theirComment(ctx, q, threadID, replyTo, "reply_to")
		if err != nil {
			return err
		}
		if target.Hidden && Platform(account.Platform) == Instagram {
			// Instagram refuses replies to hidden comments.
			return ErrCommentUnavailable
		}
		row, err := q.AddCommentReply(ctx, socialdb.AddCommentReplyParams{
			ThreadID: threadID, AccountID: account.ID, ReplyTo: uuid.NullUUID{UUID: target.ID, Valid: true}, Text: &text,
			SentBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := q.NoteReply(ctx, socialdb.NoteReplyParams{ID: threadID, At: row.OccurredAt}); err != nil {
			return err
		}
		if _, err := s.inserter.InsertTx(ctx, tx, CommentReplyArgs{TenantID: m.Tenant.ID, CommentID: row.ID}, nil); err != nil {
			return err
		}
		all, err := toComments(ctx, tx, []socialdb.SocialComment{row})
		if err != nil {
			return err
		}
		out = all[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_comment.replied", EntityType: "social_thread",
			EntityID: threadID, Metadata: map[string]any{"comment_id": row.ID, "reply_to": target.ID, "platform": account.Platform},
		})
	})
	return out, wrap("replying to a comment", err)
}

// ModerateComment asks for one of the person's comments to be hidden,
// shown again or deleted on Meta, done in the background
// (ModerateWorker). Hiding and showing are for whoever replies; deleting,
// which cannot be undone, for owners and admins.
func (s *Service) ModerateComment(ctx context.Context, user auth.User, m tenants.Membership, threadID, commentID uuid.UUID, action Moderation) (Comment, error) {
	need := tenants.InboxReply
	switch action {
	case Hide, Unhide:
	case Delete:
		need = tenants.SocialManage
	default:
		return Comment{}, invalid("action", "action must be hide, unhide or delete.")
	}
	if err := allowed(m, need); err != nil {
		return Comment{}, err
	}
	if !s.metaOn() {
		return Comment{}, ErrOff
	}
	var out Comment
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		c, account, err := theirComment(ctx, q, threadID, commentID, "")
		if err != nil {
			return err
		}
		a := string(action)
		if err := q.RequestModeration(ctx, socialdb.RequestModerationParams{
			ID: c.ID, Moderation: &a, ModeratedBy: uuid.NullUUID{UUID: user.ID, Valid: true},
		}); err != nil {
			return err
		}
		if _, err := s.inserter.InsertTx(ctx, tx, ModerateArgs{TenantID: m.Tenant.ID, CommentID: c.ID}, nil); err != nil {
			return err
		}
		row, err := q.GetCommentForUpdate(ctx, c.ID)
		if err != nil {
			return err
		}
		all, err := toComments(ctx, tx, []socialdb.SocialComment{row})
		if err != nil {
			return err
		}
		out = all[0]
		return audit.Record(ctx, tx, audit.Event{
			TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: "social_comment." + moderationAudit[action],
			EntityType: "social_thread", EntityID: threadID,
			Metadata: map[string]any{"comment_id": c.ID, "platform": account.Platform},
		})
	})
	return out, wrap("moderating a comment", err)
}

var moderationAudit = map[Moderation]string{Hide: "hidden", Unhide: "unhidden", Delete: "deleted"}

func toComments(ctx context.Context, tx pgx.Tx, rows []socialdb.SocialComment) ([]Comment, error) {
	var ids []uuid.UUID
	for _, r := range rows {
		if r.SentBy.Valid {
			ids = append(ids, r.SentBy.UUID)
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Comment, len(rows))
	for i, r := range rows {
		c := Comment{
			ID: r.ID, ThreadID: r.ThreadID, Direction: Direction(r.Direction), Text: r.Text, Status: MessageStatus(r.Status),
			Hidden: r.Hidden, EditedAt: r.EditedAt, RemovedAt: r.RemovedAt, OccurredAt: r.OccurredAt, CreatedAt: r.CreatedAt,
		}
		if r.ReplyTo.Valid {
			id := r.ReplyTo.UUID
			c.ReplyTo = &id
		}
		if r.Failure != nil {
			f := Failure(*r.Failure)
			c.Failure = &f
		}
		if r.Moderation != nil {
			mo := Moderation(*r.Moderation)
			c.Moderation = &mo
		}
		if r.ModerationFailure != nil {
			f := Failure(*r.ModerationFailure)
			c.ModerationFailure = &f
		}
		if r.SentBy.Valid {
			c.SentBy = &Teammate{ID: r.SentBy.UUID, DisplayName: team[r.SentBy.UUID].DisplayName}
		}
		out[i] = c
	}
	return out, nil
}
