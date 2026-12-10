package database_test

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// metaID returns a random id of the shape Meta gives Pages and people.
func metaID() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000_000_000))
	return fmt.Sprintf("1%015d", n.Int64())
}

// seedSocial connects a Facebook Page for d, with one conversation, linked
// to d's person, holding one message from them, and one comment thread
// holding one comment. All fictional.
func seedSocial(t *testing.T, d *tenantData) {
	t.Helper()
	ctx := t.Context()
	err := inUserAndTenant(t, d.tenant.ID, d.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		var err error
		d.account, err = q.CreateAccount(ctx, socialdb.CreateAccountParams{
			Platform: "facebook", ExternalID: metaID(), Name: "Example Page", AccessToken: []byte("sealed"), ConnectedBy: d.user.ID,
		})
		if err != nil {
			return fmt.Errorf("account: %w", err)
		}
		at := time.Now().Add(-time.Hour)
		threadID, err := q.StartThread(ctx, socialdb.StartThreadParams{AccountID: d.account.ID, ParticipantID: metaID(), At: at})
		if err != nil {
			return fmt.Errorf("thread: %w", err)
		}
		if err := q.UpdateThread(ctx, socialdb.UpdateThreadParams{
			ID: threadID, Status: "open", Unread: true, PersonID: uuid.NullUUID{UUID: d.person.ID, Valid: true},
		}); err != nil {
			return fmt.Errorf("linking: %w", err)
		}
		mid, text := "m_"+metaID(), "Hello, is the office open on Friday?"
		messageID, err := q.AddReceived(ctx, socialdb.AddReceivedParams{
			ThreadID: threadID, AccountID: d.account.ID, Direction: "in", ExternalID: &mid, Text: &text,
			Attachments: []string{}, Status: "received", OccurredAt: at,
		})
		if err != nil {
			return fmt.Errorf("message: %w", err)
		}
		if err := q.NoteInbound(ctx, socialdb.NoteInboundParams{ID: threadID, At: at}); err != nil {
			return err
		}
		if d.thread, err = q.GetThreadForUpdate(ctx, threadID); err != nil {
			return err
		}
		if d.message, err = q.GetMessageForUpdate(ctx, messageID); err != nil {
			return err
		}
		postID, err := q.CreatePost(ctx, socialdb.CreatePostParams{
			AccountID: d.account.ID, Text: "Office hours this Friday, 9 to 5.", CreatedBy: d.user.ID,
		})
		if err != nil {
			return fmt.Errorf("post: %w", err)
		}
		if d.post, err = q.GetPostForUpdate(ctx, postID); err != nil {
			return err
		}
		// A comment thread on one of the Page's posts, with one comment
		// from someone (decision 0035), so every table holds a row.
		postExternal, commenter := metaID()+"_"+metaID(), metaID()
		commentThreadID, err := q.StartCommentThread(ctx, socialdb.StartCommentThreadParams{
			AccountID: d.account.ID, PostExternalID: &postExternal, ParticipantID: commenter, At: at,
		})
		if err != nil {
			return fmt.Errorf("comment thread: %w", err)
		}
		commentExternal, commentText := postExternal+"_"+metaID(), "Will the office be open over the holidays?"
		if _, err := q.AddComment(ctx, socialdb.AddCommentParams{
			ThreadID: commentThreadID, AccountID: d.account.ID, Direction: "in", ExternalID: &commentExternal,
			Text: &commentText, Status: "received", OccurredAt: at,
		}); err != nil {
			return fmt.Errorf("comment: %w", err)
		}
		// A picture on the post. Its file would be in the store (decision
		// 0034); these tests need only the row.
		mediaID := uuid.Must(uuid.NewV7())
		if d.media, err = q.CreateMedia(ctx, socialdb.CreateMediaParams{
			ID: mediaID, FileKey: files.MediaKey(d.tenant.ID, mediaID), ByteSize: 1024, Width: 1080, Height: 1080, UploadedBy: d.user.ID,
		}); err != nil {
			return fmt.Errorf("media: %w", err)
		}
		alt := "The office's front door"
		if _, err := q.AttachMedia(ctx, socialdb.AttachMediaParams{
			ID: mediaID, PostID: uuid.NullUUID{UUID: postID, Valid: true}, Position: pgtype.Int2{Int16: 0, Valid: true}, AltText: &alt,
		}); err != nil {
			return fmt.Errorf("attaching: %w", err)
		}
		// The Page's auto-replies (decision 0041).
		instant := "Thanks for writing. We answer within two working days."
		if _, err := q.SetAutoReplies(ctx, socialdb.SetAutoRepliesParams{
			AccountID: d.account.ID, InstantOn: true, InstantEn: &instant, Days: []int16{1, 2, 3, 4, 5},
			Opens: pgtype.Time{Microseconds: 9 * 3600e6, Valid: true}, Closes: pgtype.Time{Microseconds: 17 * 3600e6, Valid: true},
			UpdatedBy: d.user.ID,
		}); err != nil {
			return fmt.Errorf("auto-replies: %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seeding the social inbox: %v", err)
	}
}

func TestTenantCannotReadOrWriteAnotherTenantsAutoReplies(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.GetAutoReplies(ctx, f.b.account.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's auto-replies: err = %v", err)
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM social_auto_replies").Scan(&n); err != nil {
			return err
		}
		if n != 1 {
			t.Errorf("tenant A sees %d auto-reply rows, want only its own", n)
		}
		tag, err := tx.Exec(ctx, "UPDATE social_auto_replies SET away_on = false WHERE account_id = $1", f.b.account.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's auto-reply rows", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// writ_app has no DELETE: settings are changed, not removed.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM social_auto_replies")
		return err
	})
	requireSQLState(t, err, "42501")
	// Writing a row for tenant B's account from tenant A fails: the
	// policy's check, or the account is not tenant A's.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO social_auto_replies (tenant_id, account_id, updated_by) VALUES ($1, $2, $3)`,
			f.b.tenant.ID, f.b.account.ID, f.a.user.ID)
		return err
	})
	requireSQLState(t, err, "42501")
	// Tenant B's second Page, with no auto-replies yet.
	var second socialdb.SocialAccount
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		var err error
		second, err = socialdb.New(tx).CreateAccount(ctx, socialdb.CreateAccountParams{
			Platform: "facebook", ExternalID: metaID(), Name: "Second Page", AccessToken: []byte("sealed"), ConnectedBy: f.b.user.ID,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO social_auto_replies (tenant_id, account_id, updated_by) VALUES ($1, $2, $3)`,
			f.a.tenant.ID, second.ID, f.a.user.ID)
		return err
	})
	requireSQLState(t, err, "23503")

	// An auto-reply is written by no one on the team.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO social_messages (tenant_id, thread_id, account_id, direction, text, status, sent_by,
			auto_reply, occurred_at) VALUES ($1, $2, $3, 'out', 'Thanks.', 'queued', $4, 'instant', now())`,
			f.a.tenant.ID, f.a.thread.ID, f.a.account.ID, f.a.user.ID)
		return err
	})
	requireSQLState(t, err, "23514")
}

func TestTenantCannotReadOrWriteAnotherTenantsSocialInbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.GetAccount(ctx, f.b.account.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's account: err = %v", err)
		}
		if _, err := q.GetAccountByExternalID(ctx, socialdb.GetAccountByExternalIDParams{
			Platform: "facebook", ExternalID: f.b.account.ExternalID,
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A finding tenant B's account by Meta's id: err = %v", err)
		}
		if _, err := q.GetThread(ctx, f.b.thread.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's conversation: err = %v", err)
		}
		if _, err := q.GetMessageForUpdate(ctx, f.b.message.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's message: err = %v", err)
		}
		conversations := "messages"
		threads, err := q.ListThreads(ctx, socialdb.ListThreadsParams{Kind: &conversations, PageSize: 100})
		if err != nil || len(threads) != 1 || threads[0].ID != f.a.thread.ID {
			t.Errorf("the inbox = %+v (%v), want tenant A's conversation only", threads, err)
		}
		if threads[0].Preview == "" || threads[0].Platform != "facebook" {
			t.Errorf("the conversation is shown as %+v", threads[0])
		}
		messages, err := q.ListMessages(ctx, socialdb.ListMessagesParams{ThreadID: f.b.thread.ID, PageSize: 100})
		if err != nil || len(messages) != 0 {
			t.Errorf("tenant A listing tenant B's messages: %d (%v)", len(messages), err)
		}
		if _, err := q.DisconnectAccount(ctx, f.b.account.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A disconnecting tenant B's account: err = %v", err)
		}
		if n, err := q.DeleteThread(ctx, f.b.thread.ID); err != nil || n != 0 {
			t.Errorf("tenant A deleting tenant B's conversation: %d (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		for _, sql := range []string{
			"UPDATE social_accounts SET name = 'Taken' WHERE tenant_id = $1",
			"UPDATE social_threads SET unread = false WHERE tenant_id = $1",
			"UPDATE social_messages SET text = 'Changed' WHERE tenant_id = $1",
		} {
			tag, err := tx.Exec(ctx, sql, f.b.tenant.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("%s: tenant A changed %d of tenant B's rows", sql, tag.RowsAffected())
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO social_accounts (tenant_id, platform, external_id, name, access_token, connected_by) VALUES ($1, 'facebook', $2, 'x', '\\x00', $3)",
		f.b.tenant.ID, metaID(), f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO social_threads (tenant_id, account_id, participant_id, last_message_at) VALUES ($1, $2, $3, now())",
		f.b.tenant.ID, f.b.account.ID, metaID()), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO social_messages (tenant_id, thread_id, account_id, direction, external_id, status, occurred_at) VALUES ($1, $2, $3, 'in', 'm_x', 'received', now())",
		f.b.tenant.ID, f.b.thread.ID, f.b.account.ID), insufficientPrivilege)
	for _, table := range []string{"social_accounts", "social_threads", "social_messages"} {
		requireSQLState(t, inA(t, "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
		// Nothing is deleted by the application.
		requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()), insufficientPrivilege)
	}
	// A conversation names only this tenant's account and people; a
	// message only this tenant's conversation.
	requireSQLState(t, inA(t, "INSERT INTO social_threads (tenant_id, account_id, participant_id, last_message_at) VALUES ($1, $2, $3, now())",
		f.a.tenant.ID, f.b.account.ID, metaID()), "23503")
	requireSQLState(t, inA(t, "UPDATE social_threads SET person_id = $1 WHERE id = $2", f.b.person.ID, f.a.thread.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO social_messages (tenant_id, thread_id, account_id, direction, external_id, status, occurred_at) VALUES ($1, $2, $3, 'in', 'm_x', 'received', now())",
		f.a.tenant.ID, f.b.thread.ID, f.a.account.ID), "23503")
	// Limits the database keeps: Meta's ids are numbers, a connected
	// account has a token and a disconnected one none, a message from the
	// person is received and has Meta's id, only a failed reply says why,
	// and a message is kept once.
	requireSQLState(t, inA(t, "UPDATE social_accounts SET external_id = 'abc' WHERE id = $1", f.a.account.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_accounts SET access_token = NULL WHERE id = $1", f.a.account.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_accounts SET status = 'disconnected', disconnected_at = now() WHERE id = $1", f.a.account.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_messages SET status = 'sent' WHERE id = $1", f.a.message.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_messages SET external_id = NULL WHERE id = $1", f.a.message.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_messages SET failure = 'unknown' WHERE id = $1", f.a.message.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_threads SET participant_id = '12x' WHERE id = $1", f.a.thread.ID), "23514")
	requireSQLState(t, inA(t, "INSERT INTO social_messages (tenant_id, thread_id, account_id, direction, external_id, status, occurred_at) VALUES ($1, $2, $3, 'in', $4, 'received', now())",
		f.a.tenant.ID, f.a.thread.ID, f.a.account.ID, *f.a.message.ExternalID), "23505")
	requireSQLState(t, inA(t, "INSERT INTO social_threads (tenant_id, account_id, participant_id, last_message_at) VALUES ($1, $2, $3, now())",
		f.a.tenant.ID, f.a.account.ID, f.a.thread.ParticipantID), "23505")
}

// One account is connected to one tenant at a time, so that an office's
// Page cannot also be a campaign's.
func TestASocialAccountIsConnectedToOneTenantAtATime(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	connectInB := func() error {
		return inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
			_, err := socialdb.New(tx).CreateAccount(ctx, socialdb.CreateAccountParams{
				Platform: "facebook", ExternalID: f.a.account.ExternalID, Name: "Example Page",
				AccessToken: []byte("sealed"), ConnectedBy: f.b.user.ID,
			})
			return err
		})
	}
	requireSQLState(t, connectInB(), "23505")
	// The same id on the other platform is another account.
	err := inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		_, err := socialdb.New(tx).CreateAccount(ctx, socialdb.CreateAccountParams{
			Platform: "instagram", ExternalID: f.a.account.ExternalID, Name: "example", AccessToken: []byte("sealed"),
			ConnectedBy: f.b.user.ID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("connecting the Instagram account with that id: %v", err)
	}
	// Once tenant A disconnects it, tenant B may connect it; tenant A's
	// conversations stay tenant A's.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		row, err := socialdb.New(tx).DisconnectAccount(ctx, f.a.account.ID)
		if err == nil && (row.AccessToken != nil || row.Status != "disconnected" || row.DisconnectedAt == nil) {
			t.Errorf("disconnected = %+v", row)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := connectInB(); err != nil {
		t.Fatalf("connecting after tenant A let go: %v", err)
	}
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.GetThread(ctx, f.a.thread.ID); err != nil {
			t.Errorf("tenant A's conversation after disconnecting: %v", err)
		}
		// And tenant A cannot connect it again while tenant B has it.
		_, err := q.ReconnectAccount(ctx, socialdb.ReconnectAccountParams{
			ID: f.a.account.ID, Name: "Example Page", AccessToken: []byte("sealed"), ConnectedBy: f.a.user.ID,
		})
		return err
	})
	requireSQLState(t, err, "23505")
}

func TestSocialAccountLookupIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.find_social_account(text, text)'::regprocedure`,
	).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
	if err != nil {
		t.Fatal(err)
	}
	if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
		t.Errorf("owner=%s security definer=%v writ_app execute=%v public execute=%v",
			owner, securityDefiner, appCanExecute, publicCanExecute)
	}
	if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
		t.Errorf("function settings = %v, want a fixed search_path", config)
	}

	f := newFixture(t)
	// A disconnected account is not found.
	var gone socialdb.SocialAccount
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		row, err := q.CreateAccount(ctx, socialdb.CreateAccountParams{
			Platform: "instagram", ExternalID: metaID(), Name: "example", AccessToken: []byte("sealed"), ConnectedBy: f.b.user.ID,
		})
		if err != nil {
			return err
		}
		gone, err = q.DisconnectAccount(ctx, row.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		found, err := q.FindAccount(ctx, socialdb.FindAccountParams{Platform: "facebook", ExternalID: f.b.account.ExternalID})
		if err != nil {
			return err
		}
		if found.TenantID != f.b.tenant.ID || found.AccountID != f.b.account.ID {
			t.Errorf("found %+v, want tenant B's account", found)
		}
		for _, p := range []socialdb.FindAccountParams{
			{Platform: "instagram", ExternalID: f.b.account.ExternalID},
			{Platform: "instagram", ExternalID: gone.ExternalID},
			{Platform: "facebook", ExternalID: metaID()},
			{Platform: "facebook", ExternalID: "%"},
			{Platform: "facebook", ExternalID: ""},
			{Platform: "", ExternalID: f.b.account.ExternalID},
		} {
			if _, err := q.FindAccount(ctx, p); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindAccount(%+v) err = %v, want no rows", p, err)
			}
		}
		// The settings it uses are cleared again, and writ_app sees
		// nothing by setting them itself.
		for _, name := range []string{"app.social_platform", "app.social_external_id"} {
			var setting string
			if err := tx.QueryRow(ctx, "SELECT current_setting($1, true)", name).Scan(&setting); err != nil {
				return err
			}
			if setting != "" {
				t.Errorf("%s is left as %q", name, setting)
			}
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.social_platform', 'facebook', true), set_config('app.social_external_id', $1, true)",
			f.b.account.ExternalID); err != nil {
			return err
		}
		if n := visibleRows(t, tx)["social_accounts"]; n != 0 {
			t.Errorf("writ_app sees %d accounts by setting the lookup settings itself", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Inside tenant A, tenant B's account is found by Meta's id (it is how
	// a webhook is routed) but only as ids: the row stays hidden.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		found, err := q.FindAccount(ctx, socialdb.FindAccountParams{Platform: "facebook", ExternalID: f.b.account.ExternalID})
		if err != nil || found.AccountID != f.b.account.ID {
			t.Errorf("found %+v (%v)", found, err)
		}
		if _, err := q.GetAccount(ctx, found.AccountID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading the found account: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSocialPageInUseIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.social_page_in_use(text)'::regprocedure`,
	).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
	if err != nil {
		t.Fatal(err)
	}
	if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
		t.Errorf("owner=%s security definer=%v writ_app execute=%v public execute=%v",
			owner, securityDefiner, appCanExecute, publicCanExecute)
	}
	if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
		t.Errorf("function settings = %v, want a fixed search_path", config)
	}

	f := newFixture(t)
	// Tenant B connects an Instagram account linked to a Page of its own,
	// and one linked to a Page that is then disconnected along with it.
	pageOfIG, gonePage := metaID(), metaID()
	var gone socialdb.SocialAccount
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.CreateAccount(ctx, socialdb.CreateAccountParams{
			Platform: "instagram", ExternalID: metaID(), Name: "example", AccessToken: []byte("sealed"),
			ConnectedBy: f.b.user.ID, LinkedPageID: &pageOfIG,
		}); err != nil {
			return err
		}
		row, err := q.CreateAccount(ctx, socialdb.CreateAccountParams{
			Platform: "instagram", ExternalID: metaID(), Name: "example two", AccessToken: []byte("sealed"),
			ConnectedBy: f.b.user.ID, LinkedPageID: &gonePage,
		})
		if err != nil {
			return err
		}
		gone, err = q.DisconnectAccount(ctx, row.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// A Facebook Page cannot claim a linked Page.
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		_, err := socialdb.New(tx).CreateAccount(ctx, socialdb.CreateAccountParams{
			Platform: "facebook", ExternalID: metaID(), Name: "x", AccessToken: []byte("sealed"),
			ConnectedBy: f.b.user.ID, LinkedPageID: &pageOfIG,
		})
		return err
	})
	requireSQLState(t, err, "23514")

	// From tenant A, and with no tenant, the answer covers every tenant,
	// and is only yes or no.
	for name, tenantID := range map[string]uuid.UUID{"no tenant": uuid.Nil, "tenant A": f.a.tenant.ID} {
		err = database.WithSystem(ctx, db.App, tenantID, func(tx pgx.Tx) error {
			q := socialdb.New(tx)
			for page, want := range map[string]bool{
				f.b.account.ExternalID: true,  // tenant B's Facebook Page
				pageOfIG:               true,  // the Page of tenant B's Instagram account
				gonePage:               false, // its account is disconnected
				gone.ExternalID:        false, // an Instagram id is not a Page
				metaID():               false,
				"%":                    false,
				"":                     false,
			} {
				got, err := q.PageInUse(ctx, page)
				if err != nil {
					return err
				}
				if got != want {
					t.Errorf("%s: PageInUse(%q) = %v, want %v", name, page, got, want)
				}
			}
			var setting string
			if err := tx.QueryRow(ctx, "SELECT current_setting('app.social_page_id', true)").Scan(&setting); err != nil {
				return err
			}
			if setting != "" {
				t.Errorf("app.social_page_id is left as %q", setting)
			}
			// writ_app sees nothing by setting it itself.
			if _, err := tx.Exec(ctx, "SELECT set_config('app.social_page_id', $1, true)", pageOfIG); err != nil {
				return err
			}
			if n := visibleRows(t, tx)["social_accounts"]; tenantID == uuid.Nil && n != 0 {
				t.Errorf("writ_app sees %d accounts by setting the lookup setting itself", n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestTenantCannotReadOrWriteAnotherTenantsPosts(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.GetPost(ctx, f.b.post.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's post: err = %v", err)
		}
		if _, err := q.GetPostForUpdate(ctx, f.b.post.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A locking tenant B's post: err = %v", err)
		}
		posts, err := q.ListPosts(ctx, socialdb.ListPostsParams{PageSize: 100})
		if err != nil || len(posts) != 1 || posts[0].ID != f.a.post.ID || posts[0].Platform != "facebook" {
			t.Errorf("the posts = %+v (%v), want tenant A's only", posts, err)
		}
		// Changing tenant B's post through the queries changes nothing.
		if err := q.EditPost(ctx, socialdb.EditPostParams{ID: f.b.post.ID, AccountID: f.b.account.ID, Text: "Changed"}); err != nil {
			return err
		}
		if err := q.DeletePost(ctx, f.b.post.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		p, err := socialdb.New(tx).GetPostForUpdate(ctx, f.b.post.ID)
		if err != nil || p.Text != f.b.post.Text || p.DeletedAt != nil {
			t.Errorf("tenant B's post after tenant A tried = %+v (%v)", p, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE social_posts SET text = 'Changed' WHERE tenant_id = $1", f.b.tenant.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's posts", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "INSERT INTO social_posts (tenant_id, account_id, text, created_by) VALUES ($1, $2, 'x', $3)",
		f.b.tenant.ID, f.b.account.ID, f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE social_posts SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM social_posts"), insufficientPrivilege)
	// A post goes to this tenant's accounts only.
	requireSQLState(t, inA(t, "INSERT INTO social_posts (tenant_id, account_id, text, created_by) VALUES ($1, $2, 'x', $3)",
		f.a.tenant.ID, f.b.account.ID, f.a.user.ID), "23503")
	requireSQLState(t, inA(t, "UPDATE social_posts SET account_id = $1 WHERE id = $2", f.b.account.ID, f.a.post.ID), "23503")
	// Limits the database keeps: text, an http(s) link, a failure only
	// when failed, approval before scheduling, a time when published, and
	// no deleting while publishing.
	for _, sql := range []string{
		"UPDATE social_posts SET text = ' ' WHERE id = $1",
		"UPDATE social_posts SET link = 'javascript:alert(1)' WHERE id = $1",
		"UPDATE social_posts SET failure = 'unknown' WHERE id = $1",
		"UPDATE social_posts SET status = 'failed' WHERE id = $1",
		"UPDATE social_posts SET status = 'scheduled' WHERE id = $1",
		"UPDATE social_posts SET status = 'published', approved_by = created_by, approved_at = now() WHERE id = $1",
		"UPDATE social_posts SET status = 'publishing', approved_by = created_by, approved_at = now(), deleted_at = now() WHERE id = $1",
		"UPDATE social_posts SET status = 'sent' WHERE id = $1",
	} {
		requireSQLState(t, inA(t, sql, f.a.post.ID), "23514")
	}
}

func TestTenantCannotReadOrWriteAnotherTenantsMedia(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		if _, err := q.GetMedia(ctx, f.b.media.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's picture: err = %v", err)
		}
		got, err := q.ListPostMedia(ctx, []uuid.UUID{f.a.post.ID, f.b.post.ID})
		if err != nil || len(got) != 1 || got[0].ID != f.a.media.ID {
			t.Errorf("the pictures = %+v (%v), want tenant A's only", got, err)
		}
		// Attaching tenant B's picture, or taking it off its post,
		// changes nothing.
		n, err := q.AttachMedia(ctx, socialdb.AttachMediaParams{
			ID: f.b.media.ID, PostID: uuid.NullUUID{UUID: f.a.post.ID, Valid: true}, Position: pgtype.Int2{Int16: 1, Valid: true},
		})
		if err != nil || n != 0 {
			t.Errorf("tenant A attaching tenant B's picture: %d rows, %v", n, err)
		}
		if err := q.DetachPostMedia(ctx, uuid.NullUUID{UUID: f.b.post.ID, Valid: true}); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE social_media SET alt_text = 'Changed' WHERE tenant_id = $1", f.b.tenant.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's pictures", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		m, err := socialdb.New(tx).GetMedia(ctx, f.b.media.ID)
		if err != nil || !m.PostID.Valid || m.PostID.UUID != f.b.post.ID || m.AltText == nil || *m.AltText != "The office's front door" {
			t.Errorf("tenant B's picture after tenant A tried = %+v (%v)", m, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	// A row in tenant B, a row moved there, and deleting: refused.
	requireSQLState(t, inA(t, `INSERT INTO social_media (id, tenant_id, file_key, content_type, byte_size, width, height, uploaded_by)
		VALUES ($1, $2, $3, 'image/jpeg', 1, 1, 1, $4)`, id, f.b.tenant.ID, files.MediaKey(f.b.tenant.ID, id), f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE social_media SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM social_media"), insufficientPrivilege)
	// Tenant A's picture on tenant B's post: no such post for the key.
	requireSQLState(t, inA(t, "UPDATE social_media SET post_id = $1, position = 5 WHERE id = $2", f.b.post.ID, f.a.media.ID), "23503")
	// The key is the row's own, in its own tenant's folder.
	for _, key := range []string{
		files.MediaKey(f.b.tenant.ID, id),
		files.MediaKey(f.a.tenant.ID, uuid.Must(uuid.NewV7())),
		files.ImportKey(f.a.tenant.ID, id),
		"tenants/" + f.a.tenant.ID.String() + "/media/" + id.String() + ".png",
	} {
		requireSQLState(t, inA(t, `INSERT INTO social_media (id, tenant_id, file_key, content_type, byte_size, width, height, uploaded_by)
			VALUES ($1, $2, $3, 'image/jpeg', 1, 1, 1, $4)`, id, f.a.tenant.ID, key, f.a.user.ID), "23514")
	}
	// Other limits the database keeps.
	for _, sql := range []string{
		"UPDATE social_media SET content_type = 'image/png' WHERE id = $1",
		"UPDATE social_media SET byte_size = 8388609 WHERE id = $1",
		"UPDATE social_media SET position = NULL WHERE id = $1",
		"UPDATE social_media SET position = 10 WHERE id = $1",
		"UPDATE social_media SET alt_text = ' ' WHERE id = $1",
		"UPDATE social_media SET post_id = NULL WHERE id = $1",
	} {
		requireSQLState(t, inA(t, sql, f.a.media.ID), "23514")
	}
	// Two pictures in one place on a post.
	requireSQLState(t, inA(t, `INSERT INTO social_media (id, tenant_id, file_key, content_type, byte_size, width, height, uploaded_by, post_id, position)
		VALUES ($1, $2, $3, 'image/jpeg', 1, 1, 1, $4, $5, 0)`, id, f.a.tenant.ID, files.MediaKey(f.a.tenant.ID, id), f.a.user.ID, f.a.post.ID), "23505")
	// An Instagram container id is digits.
	requireSQLState(t, inA(t, "UPDATE social_posts SET container_id = 'x/y', container_at = now() WHERE id = $1", f.a.post.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE social_posts SET container_id = '178000000000001' WHERE id = $1", f.a.post.ID), "23514")
}

// social_account_held_elsewhere answers only for the transaction's own
// tenant: no argument can make it ask on another tenant's behalf, and with
// no tenant it answers yes, so no history is imported.
func TestSocialAccountHeldElsewhereIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.social_account_held_elsewhere(text, text)'::regprocedure`,
	).Scan(&owner, &securityDefiner, &config, &appCanExecute, &publicCanExecute)
	if err != nil {
		t.Fatal(err)
	}
	if owner != "writ_owner" || !securityDefiner || !appCanExecute || publicCanExecute {
		t.Errorf("owner=%s security definer=%v writ_app execute=%v public execute=%v",
			owner, securityDefiner, appCanExecute, publicCanExecute)
	}
	if !slices.Contains(config, "search_path=pg_catalog, pg_temp") {
		t.Errorf("function settings = %v, want a fixed search_path", config)
	}

	f := newFixture(t)
	page := f.b.account.ExternalID // tenant B's Facebook Page
	ask := func(tenantID uuid.UUID, platform, externalID string) bool {
		t.Helper()
		var got bool
		err := database.WithSystem(ctx, db.App, tenantID, func(tx pgx.Tx) error {
			var err error
			got, err = socialdb.New(tx).AccountHeldElsewhere(ctx, socialdb.AccountHeldElsewhereParams{
				Platform: platform, ExternalID: externalID,
			})
			if err != nil {
				return err
			}
			var setting string
			if err := tx.QueryRow(ctx, "SELECT current_setting('app.social_external_id', true)").Scan(&setting); err != nil {
				return err
			}
			if setting != "" {
				t.Errorf("app.social_external_id is left as %q", setting)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if !ask(f.a.tenant.ID, "facebook", page) {
		t.Error("tenant A asking about tenant B's Page: want held elsewhere")
	}
	if ask(f.b.tenant.ID, "facebook", page) {
		t.Error("tenant B asking about its own Page: want not held elsewhere")
	}
	if ask(f.a.tenant.ID, "facebook", metaID()) {
		t.Error("an unknown Page: want not held elsewhere")
	}
	for _, bad := range [][2]string{{"facebook", "%"}, {"facebook", ""}, {"x", page}} {
		if !ask(f.b.tenant.ID, bad[0], bad[1]) {
			t.Errorf("AccountHeldElsewhere(%q, %q) = false, want true for bad input", bad[0], bad[1])
		}
	}

	// With no tenant in the transaction, the answer is yes.
	err = pgx.BeginFunc(ctx, db.App, func(tx pgx.Tx) error {
		got, err := socialdb.New(tx).AccountHeldElsewhere(ctx, socialdb.AccountHeldElsewhereParams{
			Platform: "facebook", ExternalID: page,
		})
		if err != nil {
			return err
		}
		if !got {
			t.Error("no tenant: want held elsewhere")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// An auto-reply is timed after the message it answers, even when Meta's
// clock put that message ahead of the database's.
func TestAutoReplyFollowsTheMessageItAnswers(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	ahead := time.Now().Add(time.Minute).UTC().Truncate(time.Millisecond)
	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := socialdb.New(tx)
		mid, text := "m_"+metaID(), "Are you open tomorrow?"
		if _, err := q.AddReceived(ctx, socialdb.AddReceivedParams{
			ThreadID: f.a.thread.ID, AccountID: f.a.account.ID, Direction: "in", ExternalID: &mid, Text: &text,
			Attachments: []string{}, Status: "received", OccurredAt: ahead,
		}); err != nil {
			return err
		}
		reply, kind := "The office is closed.", "away"
		msg, err := q.AddAutoReply(ctx, socialdb.AddAutoReplyParams{ThreadID: f.a.thread.ID, AccountID: f.a.account.ID, Text: &reply, AutoReply: &kind})
		if err != nil {
			return err
		}
		if !msg.OccurredAt.After(ahead) {
			t.Errorf("the auto-reply is at %v, not after the message it answers at %v", msg.OccurredAt, ahead)
		}
		if msg.OccurredAt.After(ahead.Add(time.Second)) {
			t.Errorf("the auto-reply is at %v, long after the message it answers at %v", msg.OccurredAt, ahead)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
