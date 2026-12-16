package database_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/mailboxes/mailboxesdb"
)

// seedMailbox connects a mailbox for a tenant's member as the superuser
// and returns its id.
func seedMailbox(t *testing.T, tenantID, userID uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO mailboxes (tenant_id, user_id, address, display_name, host, port, username, password_sealed, verified_at) "+
			"VALUES ($1, $2, 'pat@example.test', 'Pat', 'smtp.example.test', 587, 'pat@example.test', '\\x01', now()) RETURNING id",
		tenantID, userID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTenantCannotReadOrWriteAnotherTenantsMailboxes(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a := seedMailbox(t, f.a.tenant.ID, f.a.user.ID)
	b := seedMailbox(t, f.b.tenant.ID, f.b.user.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
		q := mailboxesdb.New(tx)
		if got, err := q.GetMailbox(ctx, f.a.user.ID); err != nil || got.ID != a {
			t.Errorf("tenant A's own mailbox: %v, %v", got.ID, err)
		}
		// The same person's mailbox in tenant B, by user, is not seen.
		if _, err := q.GetMailbox(ctx, f.b.user.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's mailbox: err = %v", err)
		}
		if _, err := q.DisconnectMailbox(ctx, f.b.user.ID); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A disconnecting tenant B's mailbox: err = %v", err)
		}
		if _, err := q.TakeSend(ctx, mailboxesdb.TakeSendParams{ID: b, Day: f.a.tenant.CreatedAt, DailyLimit: 200}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A counting a send on tenant B's mailbox: err = %v", err)
		}
		if _, err := q.MarkNeedsReconnect(ctx, b); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A marking tenant B's mailbox: err = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireSQLState(t, inA(t,
		"INSERT INTO mailboxes (tenant_id, user_id, address, display_name, host, port, username, password_sealed, verified_at) "+
			"VALUES ($1, $2, 'x@example.test', '', 'smtp.example.test', 587, 'x', '\\x01', now())",
		f.b.tenant.ID, f.a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE mailboxes SET tenant_id = $1", f.b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM mailboxes"), insufficientPrivilege)

	var untouched int
	if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM mailboxes WHERE id = $1 AND deleted_at IS NULL AND password_sealed IS NOT NULL AND needs_reconnect_since IS NULL", b).Scan(&untouched); err != nil || untouched != 1 {
		t.Errorf("tenant B's mailbox was changed: %d (%v)", untouched, err)
	}

	// Limits the database keeps.
	for _, sql := range []string{
		"UPDATE mailboxes SET port = 25",
		"UPDATE mailboxes SET host = 'smtp.example.test:25'",
		"UPDATE mailboxes SET address = E'a@example.test\\nBcc: b@example.test'",
		"UPDATE mailboxes SET display_name = E'two\\nlines'",
		"UPDATE mailboxes SET sent_count = -1",
		// A disconnected mailbox keeps no password, and a live one has one.
		"UPDATE mailboxes SET deleted_at = now()",
		"UPDATE mailboxes SET password_sealed = NULL",
	} {
		requireSQLState(t, inA(t, sql), "23514")
	}
	// One live mailbox per person per workspace.
	requireSQLState(t, inA(t,
		"INSERT INTO mailboxes (tenant_id, user_id, address, display_name, host, port, username, password_sealed, verified_at) "+
			"VALUES ($1, $2, 'x@example.test', '', 'smtp.example.test', 587, 'x', '\\x01', now())",
		f.a.tenant.ID, f.a.user.ID), "23505")
}
