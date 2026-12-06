package database_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
	"github.com/Writ-HQ/writ/api/internal/files"
)

// Documents on cases (decision 0036): each tenant sees and changes only
// its own, a row points only at its own file in its own case's folder,
// and nothing is deleted but by the purge.
func TestTenantCannotReadOrWriteAnotherTenantsDocuments(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	a, b := f.a, f.b
	addDocument := func(tenantID, userID, caseID uuid.UUID) casesdb.CaseDocument {
		t.Helper()
		id := uuid.Must(uuid.NewV7())
		key, err := files.DocumentKey(tenantID, caseID, id, "application/pdf")
		if err != nil {
			t.Fatal(err)
		}
		var row casesdb.CaseDocument
		err = inUserAndTenant(t, tenantID, userID, func(tx pgx.Tx) error {
			var err error
			row, err = casesdb.New(tx).AddCaseDocument(ctx, casesdb.AddCaseDocumentParams{
				ID: id, CaseID: caseID, Name: "Hydro bill.pdf", FileKey: key, ContentType: "application/pdf",
				ByteSize: 100, ScanStatus: "pending", UploadedBy: userID,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	docA := addDocument(a.tenant.ID, a.user.ID, a.caseRow.ID)
	docB := addDocument(b.tenant.ID, b.user.ID, b.caseRow.ID)
	inA := func(t *testing.T, sql string, args ...any) error {
		t.Helper()
		return inUserAndTenant(t, a.tenant.ID, a.user.ID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}

	err := inUserAndTenant(t, a.tenant.ID, a.user.ID, func(tx pgx.Tx) error {
		q := casesdb.New(tx)
		if _, err := q.GetCaseDocument(ctx, casesdb.GetCaseDocumentParams{ID: docB.ID, CaseID: b.caseRow.ID}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A reading tenant B's document: err = %v", err)
		}
		list, err := q.ListCaseDocuments(ctx, casesdb.ListCaseDocumentsParams{CaseID: b.caseRow.ID, PageSize: 10})
		if err != nil || len(list) != 0 {
			t.Errorf("tenant A lists %d of tenant B's documents (%v)", len(list), err)
		}
		if _, err := q.DeleteCaseDocument(ctx, casesdb.DeleteCaseDocumentParams{
			ID: docB.ID, CaseID: b.caseRow.ID, DeletedBy: uuid.NullUUID{UUID: a.user.ID, Valid: true},
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A deleting tenant B's document: err = %v", err)
		}
		// The scan's result names the file: tenant B's is not found here.
		if _, err := q.RecordDocumentScan(ctx, casesdb.RecordDocumentScanParams{FileKey: docB.FileKey, ScanStatus: "clean"}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tenant A recording tenant B's scan: err = %v", err)
		}
		tag, err := tx.Exec(ctx, "UPDATE case_documents SET name = 'Changed' WHERE tenant_id = $1", b.tenant.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			t.Errorf("tenant A changed %d of tenant B's documents", tag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inUserAndTenant(t, b.tenant.ID, b.user.ID, func(tx pgx.Tx) error {
		got, err := casesdb.New(tx).GetCaseDocument(ctx, casesdb.GetCaseDocumentParams{ID: docB.ID, CaseID: b.caseRow.ID})
		if err != nil || got.Name != "Hydro bill.pdf" || got.ScanStatus != "pending" || got.DeletedAt != nil {
			t.Errorf("tenant B's document after tenant A tried = %+v (%v)", got, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	id := uuid.Must(uuid.NewV7())
	insert := `INSERT INTO case_documents (id, tenant_id, case_id, name, file_key, content_type, byte_size, scan_status, uploaded_by)
		VALUES ($1, $2, $3, 'Letter', $4, 'application/pdf', 1, 'pending', $5)`
	keyIn := func(tenantID, caseID uuid.UUID) string {
		key, err := files.DocumentKey(tenantID, caseID, id, "application/pdf")
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	// A row in tenant B, a row moved there, and deleting: refused.
	requireSQLState(t, inA(t, insert, id, b.tenant.ID, b.caseRow.ID, keyIn(b.tenant.ID, b.caseRow.ID), a.user.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "UPDATE case_documents SET tenant_id = $1", b.tenant.ID), insufficientPrivilege)
	requireSQLState(t, inA(t, "DELETE FROM case_documents"), insufficientPrivilege)
	// A document on tenant B's case.
	requireSQLState(t, inA(t, insert, id, a.tenant.ID, b.caseRow.ID, keyIn(a.tenant.ID, b.caseRow.ID), a.user.ID), "23503")
	// The key is the row's own, in its own tenant's and case's folder.
	other := uuid.Must(uuid.NewV7())
	for _, key := range []string{
		keyIn(b.tenant.ID, a.caseRow.ID),
		keyIn(a.tenant.ID, b.caseRow.ID),
		"tenants/" + a.tenant.ID.String() + "/cases/" + a.caseRow.ID.String() + "/" + other.String() + ".pdf",
		"tenants/" + a.tenant.ID.String() + "/cases/" + a.caseRow.ID.String() + "/" + id.String() + ".jpg",
		files.MediaKey(a.tenant.ID, id),
	} {
		requireSQLState(t, inA(t, insert, id, a.tenant.ID, a.caseRow.ID, key, a.user.ID), "23514")
	}
	// Other limits the database keeps.
	for _, sql := range []string{
		"UPDATE case_documents SET content_type = 'text/html' WHERE id = $1",
		"UPDATE case_documents SET byte_size = 5242881 WHERE id = $1",
		"UPDATE case_documents SET name = ' ' WHERE id = $1",
		"UPDATE case_documents SET scan_status = 'clean' WHERE id = $1",
		"UPDATE case_documents SET scan_status = 'unknown', scanned_at = now() WHERE id = $1",
		"UPDATE case_documents SET deleted_at = now() WHERE id = $1",
	} {
		requireSQLState(t, inA(t, sql, docA.ID), "23514")
	}
	// The same document twice.
	requireSQLState(t, inA(t, insert, docA.ID, a.tenant.ID, a.caseRow.ID, docA.FileKey, a.user.ID), "23505")
}
