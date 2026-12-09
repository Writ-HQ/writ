package database_test

import (
	"crypto/rand"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging/messagingdb"
)

func TestTenantCannotReadOrWriteAnotherTenantsMailings(t *testing.T) {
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
		q := messagingdb.New(tx)
		if _, err := q.GetMailing(ctx, f.b.mailing.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's mailing: err = %v", err)
		}
		if _, err := q.GetRecipient(ctx, f.b.recipient.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's recipient: err = %v", err)
		}
		if s, err := q.GetMailSettings(ctx); err != nil || s.TenantID != f.a.tenant.ID {
			t.Errorf("tenant A's settings = %+v (%v)", s, err)
		}
		// Recording an event on another tenant's recipient changes nothing.
		if _, err := q.RecordEvent(ctx, messagingdb.RecordEventParams{ID: f.b.recipient.ID, Kind: "bounced", At: f.b.recipient.CreatedAt}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A recording an event on tenant B's recipient: err = %v", err)
		}
		for _, sql := range []string{
			"UPDATE mailings SET name = 'Taken' WHERE tenant_id = $1",
			"UPDATE mailing_recipients SET status = 'failed' WHERE tenant_id = $1",
			"UPDATE mail_settings SET from_name = 'Taken' WHERE tenant_id = $1",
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
	hash := make([]byte, 32)
	_, _ = rand.Read(hash)
	requireSQLState(t, inA(t, "INSERT INTO mailings (tenant_id, name, created_by) VALUES ($1, 'x', $2)", f.b.tenant.ID, f.a.user.ID),
		insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO mail_settings (tenant_id, from_name, reply_to, postal_address, updated_by) VALUES ($1, 'x', 'a@example.test', 'x', $2)",
		f.b.tenant.ID, f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "INSERT INTO email_suppressions (tenant_id, address_hash, reason) VALUES ($1, $2, 'bounced')", f.b.tenant.ID, hash),
		insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE mailings SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE mailing_recipients SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	// Nothing is deleted by the application, and suppressions never change.
	for _, table := range []string{"mailings", "mailing_recipients", "mail_settings", "email_suppressions"} {
		requireSQLState(t, inA(t, "DELETE FROM "+pgx.Identifier{table}.Sanitize()), insufficientPrivilege)
	}
	requireSQLState(t, inA(t, "UPDATE email_suppressions SET reason = 'complained'"), insufficientPrivilege)
	// A mailing names only this tenant's list, and a recipient only this
	// tenant's mailing and people.
	requireSQLState(t, inA(t, "UPDATE mailings SET list_id = $1 WHERE id = $2", f.b.list.ID, f.a.mailing.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO mailing_recipients (tenant_id, mailing_id, person_id, email, language) VALUES ($1, $2, $3, 'a@example.test', 'en')",
		f.a.tenant.ID, f.b.mailing.ID, f.a.person.ID), "23503")
	requireSQLState(t, inA(t, "INSERT INTO mailing_recipients (tenant_id, mailing_id, person_id, email, language) VALUES ($1, $2, $3, 'a@example.test', 'en')",
		f.a.tenant.ID, f.a.mailing.ID, f.b.person.ID), "23503")
	// Limits the database keeps: one send per person, a sent message has
	// a token, a sent mailing has content and a sender, and only drafts
	// are deleted.
	requireSQLState(t, inA(t, "INSERT INTO mailing_recipients (tenant_id, mailing_id, person_id, email, language) VALUES ($1, $2, $3, 'a@example.test', 'en')",
		f.a.tenant.ID, f.a.mailing.ID, f.a.person.ID), "23505")
	requireSQLState(t, inA(t, "UPDATE mailing_recipients SET unsubscribe_token_hash = NULL WHERE id = $1", f.a.recipient.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET subject_en = NULL, body_en = NULL WHERE id = $1", f.a.mailing.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET sent_by = NULL WHERE id = $1", f.a.mailing.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET deleted_at = now() WHERE id = $1", f.a.mailing.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET subject_en = 'Line' || chr(10) || 'break' WHERE id = $1", f.a.mailing.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mail_settings SET reply_to = 'a b@example.test'"), "23514")
	// A picture is whole, kept under its own tenant and id, and
	// described in one line.
	pic := uuid.New()
	requireSQLState(t, inA(t, "UPDATE mailings SET picture_id = $1 WHERE id = $2", pic, f.a.mailing.ID), "23514")
	for _, key := range []string{
		"tenants/" + f.b.tenant.ID.String() + "/mailings/" + pic.String() + ".jpg",
		"tenants/" + f.a.tenant.ID.String() + "/mailings/" + uuid.NewString() + ".jpg",
		"tenants/" + f.a.tenant.ID.String() + "/forms/" + pic.String() + ".jpg",
	} {
		requireSQLState(t, inA(t, "UPDATE mailings SET picture_id = $1, picture_key = $2, picture_width = 10, picture_height = 10 WHERE id = $3",
			pic, key, f.a.mailing.ID), "23514")
	}
	requireSQLState(t, inA(t, "UPDATE mailings SET picture_alt_en = 'A' || chr(10) || 'B' WHERE id = $1", f.a.mailing.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET picture_alt_fr = repeat('a', 301) WHERE id = $1", f.a.mailing.ID), "23514")
	if err := inA(t, "UPDATE mailings SET picture_id = $1, picture_key = $2, picture_width = 10, picture_height = 10 WHERE id = $3",
		pic, "tenants/"+f.a.tenant.ID.String()+"/mailings/"+pic.String()+".jpg", f.a.mailing.ID); err != nil {
		t.Errorf("a picture kept where it belongs: %v", err)
	}
	// A scheduled mailing has its time and who scheduled it; a draft has
	// neither, and only a draft says why a schedule failed (decision 0058).
	var draft uuid.UUID
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "INSERT INTO mailings (tenant_id, name, subject_en, body_en, created_by) VALUES ($1, 'Draft', 's', 'b', $2) RETURNING id",
			f.a.tenant.ID, f.a.user.ID).Scan(&draft)
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t, "UPDATE mailings SET status = 'scheduled' WHERE id = $1", draft), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET scheduled_at = now() WHERE id = $1", draft), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET status = 'scheduled', scheduled_at = now(), scheduled_by = $2, schedule_failure = 'list_gone' WHERE id = $1",
		draft, f.a.user.ID), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET schedule_failure = 'something' WHERE id = $1", draft), "23514")
	requireSQLState(t, inA(t, "UPDATE mailings SET schedule_failure = 'list_gone' WHERE id = $1", f.a.mailing.ID), "23514")
	if err := inA(t, "UPDATE mailings SET status = 'scheduled', scheduled_at = now(), scheduled_by = $2 WHERE id = $1", draft, f.a.user.ID); err != nil {
		t.Errorf("scheduling a draft: %v", err)
	}
}

func TestFindUnsubscribeIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.find_unsubscribe(bytea)'::regprocedure`,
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
	// With no tenant, the function finds exactly the one recipient whose
	// token it is given, and nothing for anything else.
	err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.FindUnsubscribe(ctx, f.b.tokenHash)
		if err != nil {
			return err
		}
		if row.TenantID != f.b.tenant.ID || row.RecipientID != f.b.recipient.ID {
			t.Errorf("found %+v, want tenant B's recipient", row)
		}
		other := make([]byte, 32)
		_, _ = rand.Read(other)
		for _, hash := range [][]byte{other, f.b.tokenHash[:31], nil} {
			if _, err := q.FindUnsubscribe(ctx, hash); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("FindUnsubscribe(%x) err = %v, want no rows", hash, err)
			}
		}
		// The setting it uses is cleared again, and writ_app sees nothing
		// by setting it itself.
		var setting string
		if err := tx.QueryRow(ctx, "SELECT current_setting('app.unsubscribe_token_hash', true)").Scan(&setting); err != nil {
			return err
		}
		if setting != "" {
			t.Errorf("the lookup setting is left as %q", setting)
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.unsubscribe_token_hash', encode($1::bytea, 'hex'), true)", f.b.tokenHash); err != nil {
			return err
		}
		if n := visibleRows(t, tx)["mailing_recipients"]; n != 0 {
			t.Errorf("writ_app sees %d recipients by setting the lookup setting itself", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Inside tenant A, tenant B's token is still found (it is how a link
	// is followed), but only its ids: the row itself stays hidden.
	err = inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := messagingdb.New(tx)
		row, err := q.FindUnsubscribe(ctx, f.b.tokenHash)
		if err != nil || row.RecipientID != f.b.recipient.ID {
			t.Errorf("found %+v (%v)", row, err)
		}
		if _, err := q.GetRecipient(ctx, row.RecipientID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading the found recipient: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
