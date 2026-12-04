package social

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/audit"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// This file is scheduled posts (decision 0025): the team writes a post
// to a Facebook Page or an Instagram account, with pictures or without
// (decision 0034), an owner or admin approves it, and a job publishes it
// at the time set.

// ErrPostState means the post is not in a state that allows this, such
// as approving one already published.
var ErrPostState = errors.New("social: the post cannot do that in its present state")

// Post limits.
const (
	MaxPostRunes = 5000
	maxLinkBytes = 2000
	MaxNoteRunes = 1000
)

// PostStatus is where a post is.
type PostStatus string

// The post statuses.
const (
	PostStatusDraft      PostStatus = "draft"
	PostStatusPending    PostStatus = "pending"
	PostStatusScheduled  PostStatus = "scheduled"
	PostStatusPublishing PostStatus = "publishing"
	PostStatusPublished  PostStatus = "published"
	PostStatusFailed     PostStatus = "failed"
)

// Post is a post to a Page or an Instagram account.
type Post struct {
	ID           uuid.UUID
	AccountID    uuid.UUID
	Platform     Platform
	Text         string
	Link         *string
	Pictures     []PostPicture
	ScheduledFor *time.Time
	Status       PostStatus
	Failure      *Failure
	ReviewNote   *string
	// Who sent it back and when, while ReviewNote is set; nil for a
	// note written before Writ recorded them.
	SentBackBy  *Teammate
	SentBackAt  *time.Time
	CreatedBy   Teammate
	SubmittedBy *Teammate
	SubmittedAt *time.Time
	ApprovedBy  *Teammate
	ApprovedAt  *time.Time
	ExternalID  *string
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// NewPost is a post to write.
type NewPost struct {
	AccountID    uuid.UUID
	Text         string
	Link         *string
	ScheduledFor *time.Time
	Pictures     []PictureInput
}

// PostPatch changes a post; nil fields stay as they are.
type PostPatch struct {
	AccountID    *uuid.UUID
	Text         *string
	Link         *string
	ScheduledFor *time.Time
	// Pictures, when not nil, replaces the post's pictures.
	Pictures      *[]PictureInput
	ClearLink     bool
	ClearSchedule bool
}

// PostFilter narrows the list of posts.
type PostFilter struct {
	Status    *PostStatus
	AccountID *uuid.UUID
	// Order is OrderNewest when empty.
	Order PostOrder
}

// PostOrder is the order of a list of posts.
type PostOrder string

// The orders.
const (
	// OrderNewest is newest first.
	OrderNewest PostOrder = "newest"
	// OrderScheduled is the next to go out first: posts with no time,
	// which go as soon as they are approved, then by time.
	OrderScheduled PostOrder = "scheduled"
)

func validPostStatus(s PostStatus) bool {
	switch s {
	case PostStatusDraft, PostStatusPending, PostStatusScheduled, PostStatusPublishing, PostStatusPublished, PostStatusFailed:
		return true
	}
	return false
}

// ListPosts returns one page of the tenant's posts, in the filter's order.
func (s *Service) ListPosts(ctx context.Context, user auth.User, m tenants.Membership, f PostFilter, cursor string, limit int) ([]Post, string, error) {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return nil, "", err
	}
	if f.Status != nil && !validPostStatus(*f.Status) {
		return nil, "", invalid("status", "status is not a post status.")
	}
	if f.Order != "" && f.Order != OrderNewest && f.Order != OrderScheduled {
		return nil, "", invalid("order", "order must be newest or scheduled.")
	}
	// Each order has its own kind of cursor (cursor.go): by schedule, the
	// post's time travels with it, since editing a post moves it.
	var after keyedCursor
	var err error
	if f.Order == OrderScheduled {
		after, err = decodeKeyedCursor(cursor)
	} else {
		after.ID, err = decodeCursor(cursor)
	}
	if err != nil {
		return nil, "", err
	}
	limit = pageSize(limit)
	p := socialdb.ListPostsParams{After: after.ID, PageSize: int32(limit + 1)} //nolint:gosec // at most MaxPageSize+1
	if f.Status != nil {
		st := string(*f.Status)
		p.Status = &st
	}
	if f.AccountID != nil {
		p.AccountID = uuid.NullUUID{UUID: *f.AccountID, Valid: true}
	}
	var out []Post
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		// A cursor names one of the tenant's posts, deleted since or not.
		// Anything else (another tenant's post, or none) is refused the
		// same way, so it tells nothing.
		if after.ID.Valid {
			ok, err := q.PostEverExisted(ctx, after.ID.UUID)
			if err != nil {
				return err
			}
			if !ok {
				return ErrInvalidCursor
			}
		}
		var rows []socialdb.ListPostsRow
		var err error
		if f.Order == OrderScheduled {
			var got []socialdb.ListPostsByScheduleRow
			got, err = q.ListPostsBySchedule(ctx, socialdb.ListPostsByScheduleParams{
				Status: p.Status, AccountID: p.AccountID, AfterID: after.ID, AfterAt: after.At, PageSize: p.PageSize,
			})
			for _, r := range got {
				rows = append(rows, socialdb.ListPostsRow(r))
			}
		} else {
			rows, err = q.ListPosts(ctx, p)
		}
		if err != nil {
			return err
		}
		out, err = toPosts(ctx, tx, rows)
		return err
	})
	if err != nil {
		return nil, "", wrap("listing posts", err)
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[limit-1]
		if f.Order == OrderScheduled {
			next = encodeKeyedCursor(last.ID, last.ScheduledFor)
		} else {
			next = encodeCursor(last.ID)
		}
	}
	return out, next, nil
}

// GetPost returns one post.
func (s *Service) GetPost(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Post, error) {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return Post{}, err
	}
	var out Post
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		var err error
		out, err = getPost(ctx, tx, id)
		return err
	})
	return out, wrap("reading a post", err)
}

func getPost(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Post, error) {
	row, err := socialdb.New(tx).GetPost(ctx, id)
	if err != nil {
		return Post{}, notFoundIfNoRows(err)
	}
	all, err := toPosts(ctx, tx, []socialdb.ListPostsRow{socialdb.ListPostsRow(row)})
	if err != nil {
		return Post{}, err
	}
	return all[0], nil
}

// CreatePost writes a draft.
func (s *Service) CreatePost(ctx context.Context, user auth.User, m tenants.Membership, n NewPost) (Post, error) {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return Post{}, err
	}
	if err := checkPost(n, time.Now()); err != nil {
		return Post{}, err
	}
	pictures, err := checkPictureInputs(n.Pictures)
	if err != nil {
		return Post{}, err
	}
	var out Post
	err = database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		platform, err := checkPostAccount(ctx, q, n.AccountID)
		if err != nil {
			return err
		}
		id, err := q.CreatePost(ctx, socialdb.CreatePostParams{
			AccountID: n.AccountID, Text: n.Text, Link: n.Link, ScheduledFor: n.ScheduledFor, CreatedBy: user.ID,
		})
		if err != nil {
			return err
		}
		if err := setPictures(ctx, q, id, pictures); err != nil {
			return err
		}
		if out, err = getPost(ctx, tx, id); err != nil {
			return err
		}
		if err := checkForPlatform(platform, out.Text, out.Link, out.Pictures); err != nil {
			return err
		}
		return recordPost(ctx, tx, m, user, "social_post.created", id, map[string]any{"pictures": len(out.Pictures)})
	})
	return out, wrap("writing a post", err)
}

// UpdatePost changes a post. One waiting for approval or scheduled goes
// back to draft.
func (s *Service) UpdatePost(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, p PostPatch) (Post, error) {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return Post{}, err
	}
	if (p.Link != nil && p.ClearLink) || (p.ScheduledFor != nil && p.ClearSchedule) {
		field := "link"
		if p.ScheduledFor != nil && p.ClearSchedule {
			field = "scheduled_for"
		}
		return Post{}, invalid(field, field+" cannot be given and cleared at once.")
	}
	var pictures []PictureInput
	if p.Pictures != nil {
		var err error
		if pictures, err = checkPictureInputs(*p.Pictures); err != nil {
			return Post{}, err
		}
	}
	var out Post
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		row, err := q.GetPostForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if st := PostStatus(row.Status); st == PostStatusPublishing || st == PostStatusPublished {
			return ErrPostState
		}
		next := NewPost{AccountID: row.AccountID, Text: row.Text, Link: row.Link, ScheduledFor: row.ScheduledFor}
		if p.AccountID != nil {
			next.AccountID = *p.AccountID
		}
		if p.Text != nil {
			next.Text = *p.Text
		}
		if p.Link != nil {
			next.Link = p.Link
		}
		if p.ClearLink {
			next.Link = nil
		}
		if p.ScheduledFor != nil {
			next.ScheduledFor = p.ScheduledFor
		}
		if p.ClearSchedule {
			next.ScheduledFor = nil
		}
		// A time already set may have passed; approving will say so.
		check := next
		if p.ScheduledFor == nil {
			check.ScheduledFor = nil
		}
		if err := checkPost(check, time.Now()); err != nil {
			return err
		}
		var platform Platform
		if next.AccountID != row.AccountID {
			if platform, err = checkPostAccount(ctx, q, next.AccountID); err != nil {
				return err
			}
		} else {
			account, err := q.GetAccount(ctx, row.AccountID)
			if err != nil {
				return err
			}
			platform = Platform(account.Platform)
		}
		if err := q.EditPost(ctx, socialdb.EditPostParams{
			ID: id, AccountID: next.AccountID, Text: next.Text, Link: next.Link, ScheduledFor: next.ScheduledFor,
		}); err != nil {
			return err
		}
		if p.Pictures != nil {
			if err := setPictures(ctx, q, id, pictures); err != nil {
				return err
			}
		}
		if out, err = getPost(ctx, tx, id); err != nil {
			return err
		}
		if err := checkForPlatform(platform, out.Text, out.Link, out.Pictures); err != nil {
			return err
		}
		return recordPost(ctx, tx, m, user, "social_post.updated", id, map[string]any{"was": row.Status, "pictures": len(out.Pictures)})
	})
	return out, wrap("changing a post", err)
}

// DeletePost removes a post from Writ, and stops it being published.
func (s *Service) DeletePost(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) error {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return err
	}
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		row, err := q.GetPostForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if PostStatus(row.Status) == PostStatusPublishing {
			return ErrPostState
		}
		if err := q.DeletePost(ctx, id); err != nil {
			return err
		}
		return recordPost(ctx, tx, m, user, "social_post.deleted", id, map[string]any{"was": row.Status})
	})
	return wrap("deleting a post", err)
}

// SubmitPost asks for a draft to be approved.
func (s *Service) SubmitPost(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Post, error) {
	if err := allowed(m, tenants.PostWrite); err != nil {
		return Post{}, err
	}
	return s.movePost(ctx, user, m, id, "social_post.submitted", func(_ pgx.Tx, q *socialdb.Queries, row socialdb.SocialPost) error {
		if PostStatus(row.Status) != PostStatusDraft {
			return ErrPostState
		}
		return q.SubmitPost(ctx, socialdb.SubmitPostParams{ID: id, UserID: uuid.NullUUID{UUID: user.ID, Valid: true}})
	})
}

// ApprovePost schedules a draft, or a post waiting for approval, to be
// published.
func (s *Service) ApprovePost(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID) (Post, error) {
	if err := allowed(m, tenants.PostApprove); err != nil {
		return Post{}, err
	}
	if !s.metaOn() {
		return Post{}, ErrOff
	}
	return s.movePost(ctx, user, m, id, "social_post.approved", func(tx pgx.Tx, q *socialdb.Queries, row socialdb.SocialPost) error {
		if st := PostStatus(row.Status); st != PostStatusDraft && st != PostStatusPending {
			return ErrPostState
		}
		account, err := q.GetAccount(ctx, row.AccountID)
		if err != nil {
			return err
		}
		if AccountStatus(account.Status) != Connected {
			return ErrDisconnected
		}
		pics, err := postPictures(ctx, q, []uuid.UUID{id})
		if err != nil {
			return err
		}
		if err := checkForPlatform(Platform(account.Platform), row.Text, row.Link, pics[id]); err != nil {
			return err
		}
		at := time.Now()
		if row.ScheduledFor != nil {
			if row.ScheduledFor.Before(at) {
				return invalid("scheduled_for", "scheduled_for has passed: choose another time, or none to publish at once.")
			}
			at = *row.ScheduledFor
		}
		approvedAt, err := q.ApprovePost(ctx, socialdb.ApprovePostParams{ID: id, UserID: uuid.NullUUID{UUID: user.ID, Valid: true}})
		if err != nil {
			return err
		}
		_, err = s.inserter.InsertTx(ctx, tx, PublishArgs{TenantID: m.Tenant.ID, PostID: id, ApprovedAt: approvedAt.UTC()},
			&river.InsertOpts{ScheduledAt: at})
		return err
	})
}

// RejectPost sends a post waiting for approval back to draft, saying why.
func (s *Service) RejectPost(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, note string) (Post, error) {
	if err := allowed(m, tenants.PostApprove); err != nil {
		return Post{}, err
	}
	note = strings.TrimSpace(note)
	switch {
	case note == "":
		return Post{}, &InvalidError{Field: "note", Required: true, Message: "note is required: say why, for the author."}
	case !utf8.ValidString(note) || strings.ContainsRune(note, 0):
		return Post{}, invalid("note", "note must be plain text.")
	case utf8.RuneCountInString(note) > MaxNoteRunes:
		return Post{}, invalid("note", "note must be at most 1000 characters.")
	}
	return s.movePost(ctx, user, m, id, "social_post.rejected", func(_ pgx.Tx, q *socialdb.Queries, row socialdb.SocialPost) error {
		if PostStatus(row.Status) != PostStatusPending {
			return ErrPostState
		}
		return q.RejectPost(ctx, socialdb.RejectPostParams{ID: id, Note: &note, UserID: uuid.NullUUID{UUID: user.ID, Valid: true}})
	})
}

// movePost locks a post, lets change act on it, records action, and
// returns the post.
func (s *Service) movePost(ctx context.Context, user auth.User, m tenants.Membership, id uuid.UUID, action string,
	change func(pgx.Tx, *socialdb.Queries, socialdb.SocialPost) error) (Post, error) {
	var out Post
	err := database.WithTenant(ctx, s.db, m.Tenant.ID, user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		row, err := q.GetPostForUpdate(ctx, id)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if err := change(tx, q, row); err != nil {
			return err
		}
		if out, err = getPost(ctx, tx, id); err != nil {
			return err
		}
		var meta map[string]any
		if out.ScheduledFor != nil && action == "social_post.approved" {
			meta = map[string]any{"scheduled_for": out.ScheduledFor.UTC()}
		}
		return recordPost(ctx, tx, m, user, action, id, meta)
	})
	return out, wrap(strings.TrimPrefix(action, "social_post."), err)
}

func recordPost(ctx context.Context, tx pgx.Tx, m tenants.Membership, user auth.User, action string, id uuid.UUID, meta map[string]any) error {
	return audit.Record(ctx, tx, audit.Event{
		TenantID: m.Tenant.ID, ActorUserID: user.ID, Action: action, EntityType: "social_post", EntityID: id, Metadata: meta,
	})
}

// checkPost checks a post's own fields; a time to publish must be after
// now.
func checkPost(n NewPost, now time.Time) error {
	switch {
	case n.AccountID == uuid.Nil:
		return &InvalidError{Field: "account_id", Required: true, Message: "account_id is required."}
	case strings.TrimSpace(n.Text) == "":
		return &InvalidError{Field: "text", Required: true, Message: "text is required."}
	case !utf8.ValidString(n.Text) || strings.ContainsRune(n.Text, 0):
		return invalid("text", "text must be plain text.")
	case utf8.RuneCountInString(n.Text) > MaxPostRunes:
		return invalid("text", "text must be at most 5000 characters.")
	}
	if n.Link != nil {
		u, err := url.Parse(*n.Link)
		if err != nil || len(*n.Link) > maxLinkBytes || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			strings.ContainsAny(*n.Link, " \t\r\n") {
			return invalid("link", "link must be an http or https address of at most 2000 characters.")
		}
	}
	if n.ScheduledFor != nil && !n.ScheduledFor.After(now) {
		return invalid("scheduled_for", "scheduled_for must be in the future.")
	}
	return nil
}

// checkPostAccount checks that a post can go to an account, a connected
// Facebook Page or Instagram account of the tenant, and returns its
// platform.
func checkPostAccount(ctx context.Context, q *socialdb.Queries, id uuid.UUID) (Platform, error) {
	account, err := q.GetAccount(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", invalid("account_id", "account_id is not one of the tenant's accounts.")
	}
	if err != nil {
		return "", err
	}
	if AccountStatus(account.Status) != Connected {
		return "", invalid("account_id", "account_id has been disconnected.")
	}
	return Platform(account.Platform), nil
}

func toPosts(ctx context.Context, tx pgx.Tx, rows []socialdb.ListPostsRow) ([]Post, error) {
	var ids, postIDs []uuid.UUID
	for _, r := range rows {
		postIDs = append(postIDs, r.ID)
		ids = append(ids, r.CreatedBy)
		for _, id := range []uuid.NullUUID{r.SubmittedBy, r.ApprovedBy, r.SentBackBy} {
			if id.Valid {
				ids = append(ids, id.UUID)
			}
		}
	}
	team, err := auth.People(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	pictures, err := postPictures(ctx, socialdb.New(tx), postIDs)
	if err != nil {
		return nil, err
	}
	mate := func(id uuid.NullUUID) *Teammate {
		if !id.Valid {
			return nil
		}
		return &Teammate{ID: id.UUID, DisplayName: team[id.UUID].DisplayName}
	}
	out := make([]Post, len(rows))
	for i, r := range rows {
		p := Post{
			ID: r.ID, AccountID: r.AccountID, Platform: Platform(r.Platform), Text: r.Text, Link: r.Link, Pictures: pictures[r.ID],
			ScheduledFor: r.ScheduledFor, Status: PostStatus(r.Status), ReviewNote: r.ReviewNote,
			SentBackBy: mate(r.SentBackBy), SentBackAt: r.SentBackAt,
			CreatedBy:   Teammate{ID: r.CreatedBy, DisplayName: team[r.CreatedBy].DisplayName},
			SubmittedBy: mate(r.SubmittedBy), SubmittedAt: r.SubmittedAt, ApprovedBy: mate(r.ApprovedBy), ApprovedAt: r.ApprovedAt,
			ExternalID: r.ExternalID, PublishedAt: r.PublishedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		if r.Failure != nil {
			f := Failure(*r.Failure)
			p.Failure = &f
		}
		out[i] = p
	}
	return out, nil
}

// PurgeDeletedPosts removes for good the posts deleted before the time
// given, with their pictures, and returns how many posts and the keys of
// the pictures' files, to delete from the store once the transaction has
// committed. Only the purge tool calls it, inside database.WithPurge.
func PurgeDeletedPosts(ctx context.Context, tx pgx.Tx, before time.Time) (int64, []string, error) {
	q := socialdb.New(tx)
	keys, err := q.PurgeMediaOfDeletedPosts(ctx, &before)
	if err != nil {
		return 0, nil, err
	}
	n, err := q.PurgeDeletedPosts(ctx, &before)
	return n, keys, err
}
