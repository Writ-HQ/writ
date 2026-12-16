package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/mailboxes/mailboxesdb"
)

// seedMailboxEmail queues an email from a tenant's member to its person as
// the superuser and returns its id.
func seedMailboxEmail(t *testing.T, d *tenantData) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO mailbox_emails (tenant_id, user_id, person_id, to_address, subject, body, status) "+
			"VALUES ($1, $2, $3, 'riley@example.test', 'About your pothole', 'Hello.', 'queued') RETURNING id",
		d.tenant.ID, d.user.ID, d.person.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTenantCannotReadOrWriteAnotherTenantsMailboxEmails(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a := seedMailboxEmail(t, &f.a)
	b := seedMailboxEmail(t, &f.b)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := mailboxesdb.New(tx)
		if got, err := q.GetEmailForUpdate(ctx, a); err != nil || got.ID != a {
			t.Errorf("tenant A's own email: %v, %v", got.ID, err)
		}
		if _, err := q.GetEmailForUpdate(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's email: err = %v", err)
		}
		list, err := q.PendingEmails(ctx, mailboxesdb.PendingEmailsParams{PersonID: f.b.person.ID, UserID: f.b.user.ID, Since: time.Unix(0, 0), PageSize: 20})
		if err != nil || len(list) != 0 {
			t.Errorf("tenant A listing tenant B's emails: %d, %v", len(list), err)
		}
		failure := "failed"
		if err := q.MarkEmailFailed(ctx, mailboxesdb.MarkEmailFailedParams{ID: b, Failure: &failure}); err != nil {
			t.Errorf("marking: %v", err)
		}
		if n, err := q.MovePersonEmails(ctx, mailboxesdb.MovePersonEmailsParams{FromPerson: f.b.person.ID, ToPerson: f.a.person.ID}); err != nil || n != 0 {
			t.Errorf("tenant A moving tenant B's emails: %d, %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t,
		"INSERT INTO mailbox_emails (tenant_id, user_id, person_id, to_address, subject, body, status) "+
			"VALUES ($1, $2, $3, 'x@example.test', 's', 't', 'queued')",
		f.b.tenant.ID, f.a.user.ID, f.b.person.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE mailbox_emails SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM mailbox_emails"), insufficientPrivilege)

	var untouched int
	if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM mailbox_emails WHERE id = $1 AND status = 'queued' AND person_id = $2", b, f.b.person.ID).Scan(&untouched); err != nil || untouched != 1 {
		t.Errorf("tenant B's email was changed: %d (%v)", untouched, err)
	}

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE mailbox_emails SET subject = E'two\\nlines'",
		"UPDATE mailbox_emails SET to_address = E'a@example.test\\nBcc: b@example.test'",
		"UPDATE mailbox_emails SET status = 'failed'",
		"UPDATE mailbox_emails SET status = 'sent', sent_at = now(), activity_id = gen_random_uuid(), finished_at = now()",
		"UPDATE mailbox_emails SET subject = ''",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
}
