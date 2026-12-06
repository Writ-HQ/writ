package database_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
)

// Email forwarded to cases (decision 0037): each tenant sees and changes
// only its own mailbox and email, an email is filed only on its own
// tenant's case, and nothing is deleted but by the purge.
func TestTenantCannotReadOrWriteAnotherTenantsCaseEmail(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, b := f.a, f.b
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, a.tenant.ID, a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, a.tenant.ID, a.user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		box, err := q.GetCaseMailbox(ctx)
		if err != nil || box.ID != a.mailbox.ID {
			t.Errorf("tenant A's mailbox = %+v (%v), want its own", box, err)
		}
		if _, err := q.GetCaseEmail(ctx, b.unfiledEmail.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's email: err = %v", err)
		}
		list, err := q.ListCaseEmails(ctx, casesdb.ListCaseEmailsParams{PageSize: 10})
		if err != nil {
			return err
		}
		for _, e := range list {
			if e.TenantID != a.tenant.ID {
				t.Errorf("tenant A lists tenant B's email %s", e.ID)
			}
		}
		if _, err := q.FileCaseEmail(ctx, casesdb.FileCaseEmailParams{
			ID: b.unfiledEmail.ID, CaseID: uuid.NullUUID{UUID: a.caseRow.ID, Valid: true}, FiledBy: uuid.NullUUID{UUID: a.user.ID, Valid: true},
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A filing tenant B's email: err = %v", err)
		}
		if _, err := q.DeleteCaseEmail(ctx, casesdb.DeleteCaseEmailParams{
			ID: b.unfiledEmail.ID, DeletedBy: uuid.NullUUID{UUID: a.user.ID, Valid: true},
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A deleting tenant B's email: err = %v", err)
		}
		for _, sql := range []string{
			"UPDATE case_emails SET subject = 'Changed' WHERE tenant_id = $1",
			"UPDATE case_mailboxes SET local_part = 'taken-over-abcdefgh' WHERE tenant_id = $1",
		} {
			tag, err := tx.Exec(ctx, sql, b.tenant.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("%s: changed %d of tenant B's rows", sql, tag.RowsAffected())
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, b.tenant.ID, b.user.ID, func(tx pgx.Tx) error {
		got, err := casesdb.New(tx).GetCaseEmail(ctx, b.unfiledEmail.ID)
		if err != nil || got.Subject != b.unfiledEmail.Subject || got.CaseID.Valid || got.DeletedAt != nil {
			t.Errorf("tenant B's email after tenant A tried = %+v (%v)", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Rows in tenant B, rows moved there, and deleting: refused.
	requireSQLState(t, inA(t, "INSERT INTO case_mailboxes (tenant_id, local_part) VALUES ($1, 'someone-else-abcdefgh')", b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE case_mailboxes SET tenant_id = $1", b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM case_mailboxes"), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE case_emails SET tenant_id = $1", b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM case_emails"), insufficientPrivilege)

	id := uuid.Must(uuid.NewV7())
	insert := `INSERT INTO case_emails (id, tenant_id, case_id, forwarded_by, message_id, subject, body, file_key, received_at, filed_at, filed_by)
		VALUES ($1, $2, $3, $4, $5, 'Subject', 'Text', $6, now(), $7, $8)`
	key := files.MailKey(a.tenant.ID, id)
	requireSQLState(t, inA(t, insert, id, b.tenant.ID, nil, a.user.ID, "<x1@example.ca>", files.MailKey(b.tenant.ID, id), nil, nil), insufficientPrivilege)
	// Filed on tenant B's case.
	requireSQLState(t, inA(t, insert, id, a.tenant.ID, b.caseRow.ID, a.user.ID, "<x2@example.ca>", nil, time.Now(), a.user.ID), "23503")
	// The file is the row's own, in its own tenant's folder; kept exactly
	// until it is filed; filed by someone.
	for _, args := range [][]any{
		{id, a.tenant.ID, nil, a.user.ID, "<x3@example.ca>", files.MailKey(b.tenant.ID, id), nil, nil},
		{id, a.tenant.ID, nil, a.user.ID, "<x4@example.ca>", files.MailKey(a.tenant.ID, uuid.New()), nil, nil},
		{id, a.tenant.ID, nil, a.user.ID, "<x5@example.ca>", nil, nil, nil},
		{id, a.tenant.ID, a.caseRow.ID, a.user.ID, "<x6@example.ca>", key, time.Now(), a.user.ID},
		{id, a.tenant.ID, a.caseRow.ID, a.user.ID, "<x7@example.ca>", nil, nil, nil},
	} {
		requireSQLState(t, inA(t, insert, args...), "23514")
	}
	// The same message twice is one email.
	requireSQLState(t, inA(t, insert, id, a.tenant.ID, nil, a.user.ID, a.unfiledEmail.MessageID, key, nil, nil), "23505")
	// The same message in another tenant is that tenant's.
	if err := inA(t, insert, id, a.tenant.ID, nil, a.user.ID, b.unfiledEmail.MessageID, key, nil, nil); err != nil {
		t.Fatalf("the same message in two tenants: %v", err)
	}
	requireSQLState(t, inA(t, "UPDATE case_emails SET deleted_at = now() WHERE id = $1", id), "23514")
	requireSQLState(t, inA(t, "UPDATE case_mailboxes SET local_part = 'Not An Address'"), "23514")
}

func TestCaseMailboxLookupIsLockedDown(t *testing.T) {
	ctx := t.Context()
	var owner string
	var securityDefiner, appCanExecute, publicCanExecute bool
	var config []string
	err := db.Superuser.QueryRow(ctx, `
		SELECT pg_get_userbyid(p.proowner), p.prosecdef, p.proconfig,
		       has_function_privilege('writ_app', p.oid, 'EXECUTE'),
		       EXISTS (SELECT 1 FROM aclexplode(p.proacl) a WHERE a.grantee = 0)
		FROM pg_proc p
		WHERE p.oid = 'public.find_case_mailbox(text)'::regprocedure`,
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
	err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		found, err := q.FindCaseMailbox(ctx, f.b.mailbox.LocalPart)
		if err != nil {
			return err
		}
		if found != f.b.tenant.ID {
			t.Errorf("found %s, want tenant B", found)
		}
		for _, lp := range []string{"", "%", "nobody-at-all-here", f.b.mailbox.LocalPart + "x", "UPPER-" + f.b.mailbox.LocalPart} {
			if got, err := q.FindCaseMailbox(ctx, lp); err != nil || got != uuid.Nil {
				t.Errorf("%q found %s (%v)", lp, got, err)
			}
		}
		// The lookup leaves nothing visible behind it.
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM case_mailboxes").Scan(&n); err != nil || n != 0 {
			t.Errorf("after the lookup %d mailboxes are visible (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// A new address replaces the old at once.
	err = inUserAndTenant(t, f.b.tenant.ID, f.b.user.ID, func(tx pgx.Tx) error {
		_, err := casesdb.New(tx).RotateCaseMailbox(ctx, "rotated-mailbox-b-"+uuid.NewString()[:8])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = database.WithSystem(ctx, db.App, uuid.Nil, func(tx pgx.Tx) error {
		got, err := casesdb.New(tx).FindCaseMailbox(ctx, f.b.mailbox.LocalPart)
		if err != nil || got != uuid.Nil {
			t.Errorf("the old address still finds %s (%v)", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// seedCaseEmail gives a seeded tenant a mailbox, an email filed on its
// case and one waiting to be filed (its file is in no store).
func seedCaseEmail(t *testing.T, d *tenantData, q *casesdb.Queries) error {
	t.Helper()
	ctx := t.Context()
	var err error
	if d.mailbox, err = q.CreateCaseMailbox(ctx, "example-office-"+uuid.NewString()[:12]); err != nil {
		return err
	}
	attachments, _ := json.Marshal([]map[string]any{{"name": "lease.pdf", "content_type": "application/pdf", "byte_size": 100, "kept": true}})
	if d.filedEmail, err = q.AddCaseEmail(ctx, casesdb.AddCaseEmailParams{
		ID: uuid.Must(uuid.NewV7()), CaseID: uuid.NullUUID{UUID: d.caseRow.ID, Valid: true}, ForwardedBy: d.user.ID,
		MessageID: "<filed-" + uuid.NewString() + "@example.ca>", Subject: "Fwd: passport [Case #1]", Body: "Please help with my passport.",
		Attachments: attachments, ReceivedAt: time.Now(), FiledBy: uuid.NullUUID{UUID: d.user.ID, Valid: true},
	}); err != nil {
		return err
	}
	id := uuid.Must(uuid.NewV7())
	key := files.MailKey(d.tenant.ID, id)
	d.unfiledEmail, err = q.AddCaseEmail(ctx, casesdb.AddCaseEmailParams{
		ID: id, ForwardedBy: d.user.ID, MessageID: "<unfiled-" + uuid.NewString() + "@example.ca>",
		Subject: "Fwd: a question", Body: "When is the office open?", Attachments: []byte("[]"), FileKey: &key, ReceivedAt: time.Now(),
	})
	return err
}
