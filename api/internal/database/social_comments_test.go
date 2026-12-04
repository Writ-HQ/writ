package database_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/purge"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// commentData is a tenant's comments (decision 0035), all fictional: on
// d's Page, a commenter's thread on one post, linked to d's person, with
// their comment and the Page's reply; the same commenter's thread on
// another post, linked to no one; and someone else's thread.
type commentData struct {
	linked, sameCommenter, someoneElse uuid.UUID
	comment, reply                     socialdb.SocialComment
}

func seedComments(t *testing.T, d *tenantData) commentData {
	t.Helper()
	ctx := t.Context()
	var out commentData
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		at := time.Now().Add(-time.Hour)
		commenter, other := metaID(), metaID()
		name := "Avery Ouellet"
		thread := func(post, participant string) (uuid.UUID, error) {
			postID := d.account.ExternalID + "_" + post
			return q.StartCommentThread(ctx, socialdb.StartCommentThreadParams{
				AccountID: d.account.ID, PostExternalID: &postID, ParticipantID: participant, ParticipantName: &name, At: at,
			})
		}
		comment := func(threadID uuid.UUID, text string) (socialdb.SocialComment, error) {
			ext := metaID() + "_" + metaID()
			id, err := q.AddComment(ctx, socialdb.AddCommentParams{
				ThreadID: threadID, AccountID: d.account.ID, Direction: "in", ExternalID: &ext, Text: &text,
				Status: "received", OccurredAt: at,
			})
			if err != nil {
				return socialdb.SocialComment{}, err
			}
			return q.GetCommentForUpdate(ctx, id)
		}
		var err error
		if out.linked, err = thread("555000000000001", commenter); err != nil {
			return fmt.Errorf("thread: %w", err)
		}
		if err := q.UpdateThread(ctx, socialdb.UpdateThreadParams{
			ID: out.linked, Status: "open", Unread: true, PersonID: uuid.NullUUID{UUID: d.person.ID, Valid: true},
		}); err != nil {
			return err
		}
		if out.comment, err = comment(out.linked, "Is the office open on Boxing Day?"); err != nil {
			return fmt.Errorf("comment: %w", err)
		}
		text := "We are closed on the 26th, open again on the 27th."
		if out.reply, err = q.AddCommentReply(ctx, socialdb.AddCommentReplyParams{
			ThreadID: out.linked, AccountID: d.account.ID, ReplyTo: uuid.NullUUID{UUID: out.comment.ID, Valid: true},
			Text: &text, SentBy: uuid.NullUUID{UUID: d.user.ID, Valid: true},
		}); err != nil {
			return fmt.Errorf("reply: %w", err)
		}
		if out.sameCommenter, err = thread("555000000000002", commenter); err != nil {
			return err
		}
		if _, err := comment(out.sameCommenter, "And on New Year's Day?"); err != nil {
			return err
		}
		if out.someoneElse, err = thread("555000000000001", other); err != nil {
			return err
		}
		_, err = comment(out.someoneElse, "Thank you for the update.")
		return err
	})
	if err != nil {
		t.Fatalf("seeding comments: %v", err)
	}
	return out
}

func TestTenantCannotReadOrWriteAnotherTenantsComments(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	ca, cb := seedComments(t, &f.a), seedComments(t, &f.b)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.GetCommentForUpdate(ctx, cb.comment.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's comment: err = %v", err)
		}
		if _, err := q.FindCommentForUpdate(ctx, socialdb.FindCommentForUpdateParams{
			AccountID: f.b.account.ID, ExternalID: cb.comment.ExternalID,
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A finding tenant B's comment by Meta's id: err = %v", err)
		}
		comments, err := q.ListComments(ctx, socialdb.ListCommentsParams{ThreadID: cb.linked, PageSize: 100})
		if err != nil || len(comments) != 0 {
			t.Errorf("tenant A listing tenant B's comments: %d (%v)", len(comments), err)
		}
		kind := "comments"
		threads, err := q.ListThreads(ctx, socialdb.ListThreadsParams{Kind: &kind, PageSize: 100})
		// The three made above, and the one every tenant gets (seedSocial).
		if err != nil || len(threads) != 4 {
			t.Fatalf("tenant A's comment threads = %d (%v), want 4", len(threads), err)
		}
		for _, th := range threads {
			if th.ID == cb.linked || th.ID == cb.sameCommenter || th.ID == cb.someoneElse || th.Kind != "comments" {
				t.Errorf("tenant A's comment threads include %+v", th)
			}
		}
		messages := "messages"
		if threads, err := q.ListThreads(ctx, socialdb.ListThreadsParams{Kind: &messages, PageSize: 100}); err != nil ||
			len(threads) != 1 || threads[0].ID != f.a.thread.ID {
			t.Errorf("tenant A's conversations = %+v (%v)", threads, err)
		}
		// The linked thread's preview is the Page's reply, its last comment.
		row, err := q.GetThread(ctx, ca.linked)
		if err != nil || row.Preview != *ca.reply.Text {
			t.Errorf("the comment thread's preview = %q (%v)", row.Preview, err)
		}
		counts, err := q.CountUnreadOpen(ctx)
		if err != nil {
			return err
		}
		got := map[string]int64{}
		for _, c := range counts {
			got[c.Kind] = c.Unread
		}
		// Three comment threads made above, and the one every tenant gets
		// (seedSocial), which starts unread too.
		if got["messages"] != 1 || got["comments"] != 4 {
			t.Errorf("unread counts = %v, want 1 conversation and 4 comment threads", got)
		}
		if _, err := q.MatchCommentEcho(ctx, socialdb.MatchCommentEchoParams{
			ExternalID: "1_2", AccountID: f.b.account.ID, Text: *cb.reply.Text,
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A matching tenant B's reply: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE social_comments SET hidden = true, text = 'Changed' WHERE tenant_id = $1", f.b.tenant.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's comments", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO social_comments (tenant_id, thread_id, account_id, direction, external_id, status, occurred_at) VALUES ($1, $2, $3, 'in', '1_2', 'received', now())",
		f.b.tenant.ID, cb.linked, f.b.account.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE social_comments SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM social_comments"), insufficientPrivilege)
	// A comment names only this tenant's thread, account and comments.
	requireSQLState(t, inA(t, "INSERT INTO social_comments (tenant_id, thread_id, account_id, direction, external_id, status, occurred_at) VALUES ($1, $2, $3, 'in', '1_2', 'received', now())",
		f.a.tenant.ID, cb.linked, f.a.account.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO social_comments (tenant_id, thread_id, account_id, direction, reply_to, text, status, occurred_at) VALUES ($1, $2, $3, 'out', $4, 'Hi', 'queued', now())",
		f.a.tenant.ID, ca.linked, f.a.account.ID, cb.comment.ID), "23503")
	// What the database keeps: a removed comment has no text, only the
	// person's comments are moderated (and by someone), Meta's ids are
	// its shape, a comment is kept once, one thread per commenter per
	// post, and a conversation has no post.
	requireSQLState(t, inA(t, "UPDATE social_comments SET removed_at = now() WHERE id = $1", ca.comment.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_comments SET moderation = 'hide', moderated_by = $2 WHERE id = $1", ca.reply.ID, f.a.user.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_comments SET moderation = 'hide' WHERE id = $1", ca.comment.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_comments SET external_id = '../x' WHERE id = $1", ca.comment.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_comments SET status = 'sent' WHERE id = $1", ca.comment.ID), "23514")
	requireSQLState(t, inA(t, "INSERT INTO social_comments (tenant_id, thread_id, account_id, direction, external_id, status, occurred_at) VALUES ($1, $2, $3, 'in', $4, 'received', now())",
		f.a.tenant.ID, ca.linked, f.a.account.ID, *ca.comment.ExternalID), "23505")
	requireSQLState(t, inA(t, "UPDATE social_threads SET participant_id = (SELECT participant_id FROM social_threads WHERE id = $2) WHERE id = $1",
		ca.someoneElse, ca.linked), "23505")
	requireSQLState(t, inA(t, "UPDATE social_threads SET post_external_id = '1_2' WHERE id = $1", f.a.thread.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_threads SET post_external_id = NULL WHERE id = $1", ca.linked), "23514")
	requireSQLState(t, inA(t, "UPDATE social_threads SET post_url = 'javascript:alert(1)' WHERE id = $1", ca.linked), "23514")
}

func TestEraseRemovesACommentersThreads(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	ca, cb := seedComments(t, &f.a), seedComments(t, &f.b)
	erased, err := purge.Erase(ctx, db.Owner, newStore(t), testErasureKey, f.a.tenant.ID, f.a.person.ID, "Ticket 14")
	if err != nil {
		t.Fatal(err)
	}
	// The conversation, the linked comment thread, and the same
	// commenter's other comment thread, which no one linked.
	if erased.Conversations != 3 {
		t.Errorf("erased = %+v, want 3 threads", erased)
	}
	count := func(sql string, id uuid.UUID) int {
		var n int
		if err := db.Superuser.QueryRow(ctx, sql, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, id := range []uuid.UUID{ca.linked, ca.sameCommenter} {
		if count("SELECT count(*) FROM social_threads WHERE id = $1", id)+
			count("SELECT count(*) FROM social_comments WHERE thread_id = $1", id) != 0 {
			t.Errorf("the erased commenter's thread %s is still there", id)
		}
	}
	// Someone else's comments on the same post, and the other tenant's
	// threads, stay.
	for _, id := range []uuid.UUID{ca.someoneElse, cb.linked, cb.sameCommenter, cb.someoneElse} {
		if count("SELECT count(*) FROM social_comments WHERE thread_id = $1", id) == 0 {
			t.Errorf("thread %s lost its comments", id)
		}
	}
}

func TestRetentionRemovesDeletedCommentThreads(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	ca := seedComments(t, &f.a)
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		n, err := socialdb.New(tx).DeleteThread(ctx, ca.someoneElse)
		if err == nil && n != 1 {
			err = fmt.Errorf("deleted %d threads", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(ctx, "UPDATE social_threads SET deleted_at = $2 WHERE id = $1", ca.someoneElse,
		time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := purge.Retention(ctx, db.Owner, newStore(t), time.Now(), purge.DefaultPeriods); err != nil {
		t.Fatal(err)
	}
	var threads, comments, kept int
	if err := db.Superuser.QueryRow(ctx, `SELECT (SELECT count(*) FROM social_threads WHERE id = $1),
		(SELECT count(*) FROM social_comments WHERE thread_id = $1),
		(SELECT count(*) FROM social_comments WHERE thread_id = $2)`, ca.someoneElse, ca.linked).Scan(&threads, &comments, &kept); err != nil {
		t.Fatal(err)
	}
	if threads != 0 || comments != 0 {
		t.Errorf("the deleted comment thread is still there: %d threads, %d comments", threads, comments)
	}
	if kept != 2 {
		t.Errorf("the linked thread has %d comments, want 2", kept)
	}
}
