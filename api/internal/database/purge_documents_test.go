package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/purge"
)

// fixtureDocument adds a PDF to a case, row and file.
func fixtureDocument(t *testing.T, store files.Store, tenantID, userID, caseID uuid.UUID) (uuid.UUID, string) {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	key, err := files.DocumentKey(tenantID, caseID, id, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, tenantID, userID, func(tx pgx.Tx) error {
		_, err := casesdb.New(tx).AddCaseDocument(t.Context(), casesdb.AddCaseDocumentParams{
			ID: id, CaseID: caseID, Name: "Letter.pdf", FileKey: key, ContentType: "application/pdf",
			ByteSize: 8, ScanStatus: "unscanned", UploadedBy: userID,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), key, []byte("%PDF-1.7")); err != nil {
		t.Fatal(err)
	}
	return id, key
}

// Retention removes documents deleted more than 90 days ago, and those of
// cases closed more than two years ago (decision 0036), rows and files;
// erasing a person removes the documents on their cases.
func TestPurgeRemovesDocuments(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	store := newStore(t)
	now := time.Now()
	oldDeleted, oldDeletedKey := fixtureDocument(t, store, f.b.tenant.ID, f.b.user.ID, f.b.caseRow.ID)
	newDeleted, newDeletedKey := fixtureDocument(t, store, f.b.tenant.ID, f.b.user.ID, f.b.caseRow.ID)
	live, liveKey := fixtureDocument(t, store, f.b.tenant.ID, f.b.user.ID, f.b.caseRow.ID)
	closedLong, closedLongKey := fixtureDocument(t, store, f.a.tenant.ID, f.a.user.ID, f.a.caseRow.ID)
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE case_documents SET deleted_at = $2, deleted_by = $3 WHERE id = $1", []any{oldDeleted, now.Add(-91 * 24 * time.Hour), f.b.user.ID}},
		{"UPDATE case_documents SET deleted_at = $2, deleted_by = $3 WHERE id = $1", []any{newDeleted, now.Add(-89 * 24 * time.Hour), f.b.user.ID}},
		{"UPDATE cases SET status = 'closed', closed_at = $2 WHERE id = $1", []any{f.a.caseRow.ID, now.Add(-731 * 24 * time.Hour)}},
	} {
		if _, err := db.Superuser.Exec(ctx, step.sql, step.args...); err != nil {
			t.Fatal(err)
		}
	}

	purged, err := purge.Retention(ctx, db.Owner, store, now, purge.DefaultPeriods)
	if err != nil {
		t.Fatal(err)
	}
	// With the fixture's own document on tenant a's closed case.
	if purged.Documents != 3 {
		t.Errorf("purged documents = %d, want 3", purged.Documents)
	}
	for _, d := range []struct {
		id   uuid.UUID
		key  string
		gone bool
	}{{oldDeleted, oldDeletedKey, true}, {closedLong, closedLongKey, true}, {newDeleted, newDeletedKey, false}, {live, liveKey, false}} {
		var there bool
		if err := db.Superuser.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM case_documents WHERE id = $1)", d.id).Scan(&there); err != nil {
			t.Fatal(err)
		}
		if there == d.gone {
			t.Errorf("document %s: still there = %v", d.id, there)
		}
		if _, err := store.Get(ctx, d.key); errors.Is(err, files.ErrNotFound) != d.gone {
			t.Errorf("document %s's file: %v", d.id, err)
		}
	}
	// The closed case itself stays: only its documents go.
	var caseThere bool
	if err := db.Superuser.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM cases WHERE id = $1)", f.a.caseRow.ID).Scan(&caseThere); err != nil || !caseThere {
		t.Errorf("the case closed two years ago is gone (%v)", err)
	}

	// Erasing tenant b's person takes the documents on their case.
	erased, err := purge.Erase(ctx, db.Owner, store, testErasureKey, f.b.tenant.ID, f.b.person.ID, "Ticket 31")
	if err != nil {
		t.Fatal(err)
	}
	// With the fixture's own document on the case.
	if erased.Documents != 3 || erased.Cases != 1 {
		t.Errorf("erased = %+v", erased)
	}
	for _, key := range []string{newDeletedKey, liveKey} {
		if _, err := store.Get(ctx, key); !errors.Is(err, files.ErrNotFound) {
			t.Errorf("%s after erasure: %v", key, err)
		}
	}
	var left int
	if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM case_documents WHERE tenant_id = $1", f.b.tenant.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("tenant b's documents left = %d (%v)", left, err)
	}
}
