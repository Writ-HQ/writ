package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

// Retention removes forwarded email deleted more than 90 days ago, and
// email no one filed within 30 days, rows and kept messages; erasing a
// person removes the email filed on their cases (decision 0037).
func TestPurgeRemovesCaseEmail(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	store := newStore(t)
	now := time.Now()
	// Tenant a's waiting email is 31 days old; tenant b's is new, and
	// b's filed one was deleted 91 days ago.
	for _, d := range []tenantData{f.a, f.b} {
		if err := store.Put(ctx, *d.unfiledEmail.FileKey, []byte("raw")); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE case_emails SET received_at = $2 WHERE id = $1", []any{f.a.unfiledEmail.ID, now.Add(-31 * 24 * time.Hour)}},
		{"UPDATE case_emails SET deleted_at = $2, deleted_by = $3 WHERE id = $1", []any{f.b.filedEmail.ID, now.Add(-91 * 24 * time.Hour), f.b.user.ID}},
	} {
		if _, err := db.Superuser.Exec(ctx, step.sql, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	purged, err := purge.Retention(ctx, db.Owner, store, now, purge.DefaultPeriods)
	if err != nil {
		t.Fatal(err)
	}
	if purged.Emails != 2 {
		t.Errorf("purged emails = %d, want 2", purged.Emails)
	}
	exists := func(id any) bool {
		var there bool
		if err := db.Superuser.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM case_emails WHERE id = $1)", id).Scan(&there); err != nil {
			t.Fatal(err)
		}
		return there
	}
	if exists(f.a.unfiledEmail.ID) || exists(f.b.filedEmail.ID) || !exists(f.a.filedEmail.ID) || !exists(f.b.unfiledEmail.ID) {
		t.Error("retention removed the wrong email")
	}
	if _, err := store.Get(ctx, *f.a.unfiledEmail.FileKey); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the old waiting message's file: %v", err)
	}
	if _, err := store.Get(ctx, *f.b.unfiledEmail.FileKey); err != nil {
		t.Errorf("the new waiting message's file: %v", err)
	}

	// Erasing tenant a's person takes the email filed on their case.
	if _, err := purge.Erase(ctx, db.Owner, store, testErasureKey, f.a.tenant.ID, f.a.person.ID, "Ticket 32"); err != nil {
		t.Fatal(err)
	}
	if exists(f.a.filedEmail.ID) {
		t.Error("the email filed on an erased person's case is still there")
	}
}
