package e2e

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

// Documents on cases (decision 0036). Every file is made here and every
// name is fictional; the malware scan's results are recorded as the
// worker records GuardDuty's.

const fictionalPDF = "%PDF-1.7\n1 0 obj << /Type /Catalog >> endobj\n% A fictional hydro bill for Alex Example\n%%EOF\n"

func documentsPath(tenantID, caseID uuid.UUID) string {
	return casePath(tenantID, caseID) + "/documents"
}

func documentPath(tenantID, caseID, documentID uuid.UUID) string {
	return documentsPath(tenantID, caseID) + "/" + documentID.String()
}

func uploadDocument(t *testing.T, api http.Handler, as person, tenantID, caseID uuid.UUID, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	target := documentsPath(tenantID, caseID) + "?" + url.Values{"name": {name}}.Encode()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+as.token)
	req.Header.Set("X-Request-ID", "req-tenants")
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

func listDocuments(t *testing.T, api http.Handler, as person, tenantID, caseID uuid.UUID) []oapi.CaseDocument {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, documentsPath(tenantID, caseID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.CaseDocumentList](t, rec).Data
}

func recordScan(t *testing.T, tenantID, caseID, documentID uuid.UUID, contentType string, status cases.ScanStatus) {
	t.Helper()
	key, err := files.DocumentKey(tenantID, caseID, documentID, contentType)
	if err != nil {
		t.Fatal(err)
	}
	if err := cases.RecordScan(t.Context(), db.App, testFiles, key, status); err != nil {
		t.Fatal(err)
	}
}

func TestCaseDocuments(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "language": "en"})
	kase := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Hydro bill is wrong"})

	// Staff add a PDF. It waits for the malware scan, and cannot be
	// opened until then.
	rec := uploadDocument(t, api, staff, tenant, kase.Id, "Facture d'Hydro – été.pdf", []byte(fictionalPDF))
	requireStatus(t, rec, http.StatusCreated)
	bill := decode[oapi.CaseDocument](t, rec)
	if bill.Name != "Facture d'Hydro – été.pdf" || bill.ContentType != oapi.CaseDocumentContentTypeApplicationpdf ||
		bill.ByteSize != len(fictionalPDF) || bill.ScanStatus != oapi.CaseDocumentScanStatusPending ||
		bill.UploadedBy == nil || bill.UploadedBy.Id != staff.id {
		t.Errorf("added = %+v", bill)
	}
	key, err := files.DocumentKey(tenant, kase.Id, bill.Id, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := testFiles.Get(t.Context(), key); err != nil || string(kept) != fictionalPDF {
		t.Errorf("the kept file = %q, %v", kept, err)
	}
	requireError(t, call(t, api, staff, http.MethodGet, documentPath(tenant, kase.Id, bill.Id)+"/file", nil), http.StatusConflict, apierror.Conflict)

	// The scan passes: the file is a five-minute link that downloads it
	// under a safe name.
	recordScan(t, tenant, kase.Id, bill.Id, "application/pdf", cases.ScanClean)
	rec = call(t, api, staff, http.MethodGet, documentPath(tenant, kase.Id, bill.Id)+"/file", nil)
	requireStatus(t, rec, http.StatusSeeOther)
	link, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || link.Host != linkHost || link.Path != "/"+key || link.Query().Get("ttl") != "5m0s" ||
		link.Query().Get("filename") != "Facture-d-Hydro-ete.pdf" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("link = %s", rec.Header().Get("Location"))
	}
	// A second result for the same file changes nothing.
	recordScan(t, tenant, kase.Id, bill.Id, "application/pdf", cases.ScanInfected)
	if got := listDocuments(t, api, staff, tenant, kase.Id); len(got) != 1 || got[0].ScanStatus != oapi.CaseDocumentScanStatusClean {
		t.Errorf("after a late result = %+v", got)
	}

	// What is not a document Writ takes, whatever it is called.
	for name, data := range map[string][]byte{
		"a web page":    []byte("<!DOCTYPE html><script>alert(1)</script>"),
		"a Word file":   []byte("PK\x03\x04\x14\x00\x06\x00fictional"),
		"a spreadsheet": []byte("first,last\nAlex,Example\n"),
		"nothing":       nil,
		"too big":       append([]byte(fictionalPDF), make([]byte, cases.MaxDocumentBytes)...),
	} {
		body := requireError(t, uploadDocument(t, api, staff, tenant, kase.Id, "letter.pdf", data), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || len(*body.Details) != 1 || *(*body.Details)[0].Field != "file" {
			t.Errorf("%s: %+v", name, body)
		}
	}
	for _, name := range []string{" ", "a\x00b", strings.Repeat("x", 201)} {
		requireError(t, uploadDocument(t, api, staff, tenant, kase.Id, name, []byte(fictionalPDF)), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}
	// Not on a case that is not there.
	requireError(t, uploadDocument(t, api, staff, tenant, uuid.New(), "letter.pdf", []byte(fictionalPDF)), http.StatusNotFound, apierror.NotFound)

	// An infected file is deleted at once; its row says so, and it never
	// opens.
	rec = uploadDocument(t, api, staff, tenant, kase.Id, "photo.png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR fictional"))
	requireStatus(t, rec, http.StatusCreated)
	photo := decode[oapi.CaseDocument](t, rec)
	recordScan(t, tenant, kase.Id, photo.Id, "image/png", cases.ScanInfected)
	photoKey, _ := files.DocumentKey(tenant, kase.Id, photo.Id, "image/png")
	if _, err := testFiles.Get(t.Context(), photoKey); !errors.Is(err, files.ErrNotFound) {
		t.Errorf("the infected file is still kept: %v", err)
	}
	got := listDocuments(t, api, staff, tenant, kase.Id)
	if len(got) != 2 || got[0].Id != bill.Id || got[1].Id != photo.Id || got[1].ScanStatus != oapi.CaseDocumentScanStatusInfected {
		t.Errorf("documents = %+v", got)
	}
	requireError(t, call(t, api, staff, http.MethodGet, documentPath(tenant, kase.Id, photo.Id)+"/file", nil), http.StatusConflict, apierror.Conflict)

	// Volunteers see none; staff may not delete; owners and admins may.
	requireError(t, call(t, api, volunteer, http.MethodGet, documentsPath(tenant, kase.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, uploadDocument(t, api, volunteer, tenant, kase.Id, "letter.pdf", []byte(fictionalPDF)), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, documentPath(tenant, kase.Id, bill.Id)+"/file", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodDelete, documentPath(tenant, kase.Id, bill.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, documentPath(tenant, kase.Id, photo.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, owner, http.MethodDelete, documentPath(tenant, kase.Id, photo.Id), nil), http.StatusNotFound, apierror.NotFound)
	if got := listDocuments(t, api, staff, tenant, kase.Id); len(got) != 1 || got[0].Id != bill.Id {
		t.Errorf("after deleting = %+v", got)
	}

	// The case's history and the audit log say what happened, by id.
	rec = call(t, api, staff, http.MethodGet, casePath(tenant, kase.Id)+"/history", nil)
	requireStatus(t, rec, http.StatusOK)
	var actions []string
	for _, e := range decode[oapi.CaseEventList](t, rec).Data {
		actions = append(actions, string(e.Action))
	}
	if strings.Join(actions, " ") != "document_deleted document_added document_added created" {
		t.Errorf("history = %v", actions)
	}
	audit := strings.Join(auditActions(t, tenant, owner), "\n")
	for _, want := range []string{"case_document.uploaded", "case_document.downloaded", "case_document.infected", "case_document.deleted"} {
		if !strings.Contains(audit, want) {
			t.Errorf("no %s in the audit log", want)
		}
	}
	if strings.Contains(audit, "Hydro") || strings.Contains(audit, "photo") {
		t.Error("a document's name is in the audit log")
	}

	// Another tenant sees nothing of it: not by its own path, nor through
	// its own case with this document's id.
	other := newTeam(t, api)
	theirs := openCase(t, api, other.people["staff"], other.tenant.Id, map[string]any{
		"person_id": addPerson(t, api, other.people["staff"], other.tenant.Id, map[string]any{"first_name": "Sam", "language": "fr"}).Id,
		"summary":   "Passport",
	})
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, documentsPath(tenant, kase.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, documentPath(other.tenant.Id, theirs.Id, bill.Id)+"/file", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodDelete, documentPath(other.tenant.Id, theirs.Id, bill.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, documentPath(other.tenant.Id, kase.Id, bill.Id)+"/file", nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, uploadDocument(t, api, other.people["staff"], other.tenant.Id, kase.Id, "letter.pdf", []byte(fictionalPDF)), http.StatusNotFound, apierror.NotFound)
	if got := listDocuments(t, api, other.people["staff"], other.tenant.Id, theirs.Id); len(got) != 0 {
		t.Errorf("the other tenant's case shows %+v", got)
	}
}

// TestCaseDocumentsFromAFolder: with files in a folder (development) there
// is no scan and no links: a document opens at once, and the API sends it.
func TestCaseDocumentsFromAFolder(t *testing.T) {
	api := newAPIFull(t, auth.Options{}, tenants.Options{}, testFiles)
	tm := newTeam(t, api)
	staff, tenant := tm.people["staff"], tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "language": "en"})
	kase := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Pension"})
	rec := uploadDocument(t, api, staff, tenant, kase.Id, "consent form.pdf", []byte(fictionalPDF))
	requireStatus(t, rec, http.StatusCreated)
	form := decode[oapi.CaseDocument](t, rec)
	if form.ScanStatus != oapi.CaseDocumentScanStatusUnscanned {
		t.Errorf("status = %s", form.ScanStatus)
	}
	rec = call(t, api, staff, http.MethodGet, documentPath(tenant, kase.Id, form.Id)+"/file", nil)
	requireStatus(t, rec, http.StatusOK)
	if rec.Header().Get("Content-Type") != "application/octet-stream" || rec.Header().Get("Cache-Control") != "no-store" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename=consent-form.pdf` || rec.Body.String() != fictionalPDF {
		t.Errorf("headers = %v", rec.Header())
	}
}
