package e2e

import (
	"encoding/base64"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/mailin"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Email forwarded to cases (decision 0037). Every message is made here
// and every name and address is fictional; messages arrive as the worker
// hands them over from SES.

const inboundDomain = "cases.example.test"

var passed = mailin.Verdicts{SPF: "PASS", DKIM: "PASS", DMARC: "PASS", Virus: "PASS"}

func tenantPath(tenantID uuid.UUID) string { return "/v1/tenants/" + tenantID.String() }

// forwarded is a message as a member's mail program forwards it: their
// text, the constituent's, and a PDF and a Word file attached.
func forwarded(from, to, subject string) []byte {
	pdf := base64.StdEncoding.EncodeToString([]byte(fictionalPDF))
	s := "From: " + from + "\nTo: " + to + "\nSubject: " + subject + "\nMessage-ID: <" + uuid.NewString() + "@example.test>\n" +
		"Content-Type: multipart/mixed; boundary=b\n\n" +
		"--b\nContent-Type: text/plain; charset=utf-8\n\nFrom Alex Example: my hydro bill is wrong.\n" +
		"--b\nContent-Type: application/pdf\nContent-Disposition: attachment; filename=\"hydro.pdf\"\nContent-Transfer-Encoding: base64\n\n" + pdf + "\n" +
		"--b\nContent-Type: application/vnd.openxmlformats-officedocument.wordprocessingml.document\nContent-Disposition: attachment; filename=\"notes.docx\"\n\nPK\x03\x04fictional\n" +
		"--b--\n"
	return []byte(strings.ReplaceAll(s, "\n", "\r\n"))
}

func newReceiver() *cases.Receiver {
	return &cases.Receiver{DB: db.App, Files: testFiles, Domain: inboundDomain, Logger: slog.New(slog.DiscardHandler)}
}

func receive(t *testing.T, r *cases.Receiver, to string, raw []byte, v mailin.Verdicts) {
	t.Helper()
	if err := r.Receive(t.Context(), mailin.Inbound{Recipients: []string{to}, Raw: raw, Verdicts: v}); err != nil {
		t.Fatal(err)
	}
}

func listEmails(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, query string) []oapi.CaseEmail {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, tenantPath(tenantID)+"/case-emails"+query, nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.CaseEmailList](t, rec).Data
}

func TestCaseEmail(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	_, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "language": "en"})
	kase := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Hydro bill is wrong"})
	r := newReceiver()

	// The forwarding address: staff see it, the same each time;
	// volunteers do not.
	requireError(t, call(t, api, volunteer, http.MethodGet, tenantPath(tenant)+"/case-mailbox", nil), http.StatusForbidden, apierror.PermissionDenied)
	rec := call(t, api, staff, http.MethodGet, tenantPath(tenant)+"/case-mailbox", nil)
	requireStatus(t, rec, http.StatusOK)
	address := decode[oapi.CaseMailbox](t, rec).Address
	if !strings.HasPrefix(address, "example-office-") || !strings.HasSuffix(address, "@"+inboundDomain) {
		t.Fatalf("address = %q", address)
	}
	if again := decode[oapi.CaseMailbox](t, call(t, api, admin, http.MethodGet, tenantPath(tenant)+"/case-mailbox", nil)).Address; again != address {
		t.Fatalf("a second look gave %q, want %q", again, address)
	}

	// Forwarded with the case's number: filed on it, the PDF a document,
	// the Word file listed and not kept.
	receive(t, r, address, forwarded("Example Staff <STAFF@example.test>", address, "Fwd: hydro [Case #"+strconv.FormatInt(kase.Number, 10)+"]"), passed)
	onCase := listEmails(t, api, staff, tenant, "?case_id="+kase.Id.String())
	if len(onCase) != 1 || onCase[0].Case == nil || onCase[0].Case.Number != kase.Number || onCase[0].ForwardedBy == nil ||
		onCase[0].ForwardedBy.Id != staff.id || len(onCase[0].Attachments) != 2 || !onCase[0].Attachments[0].Kept ||
		onCase[0].Attachments[1].Kept || onCase[0].Attachments[0].Name != "hydro.pdf" {
		t.Fatalf("on the case = %+v", onCase)
	}
	docs := listDocuments(t, api, staff, tenant, kase.Id)
	if len(docs) != 1 || docs[0].Name != "hydro.pdf" || docs[0].ScanStatus != oapi.CaseDocumentScanStatusUnscanned {
		t.Fatalf("documents = %+v", docs)
	}
	history := decode[oapi.CaseEventList](t, call(t, api, staff, http.MethodGet, casePath(tenant, kase.Id)+"/history", nil)).Data
	if !hasAction(history, oapi.EmailFiled) || !hasAction(history, oapi.DocumentAdded) {
		t.Errorf("history = %+v", history)
	}

	// Without a number: kept whole to be filed by hand.
	raw := forwarded("staff@example.test", "Office <"+address+">", "Fwd: a question")
	receive(t, r, address, raw, passed)
	// Delivered twice: one email.
	receive(t, r, address, raw, passed)
	waiting := listEmails(t, api, staff, tenant, "?filed=false")
	if len(waiting) != 1 || waiting[0].Case != nil || waiting[0].Subject != "Fwd: a question" {
		t.Fatalf("waiting = %+v", waiting)
	}
	email := waiting[0]
	key := files.MailKey(tenant, email.Id)
	if kept, err := testFiles.Get(t.Context(), key); err != nil || string(kept) != string(raw) {
		t.Fatalf("the kept message = %d bytes, %v", len(kept), err)
	}
	rec = call(t, api, volunteer, http.MethodGet, tenantPath(tenant)+"/case-emails/"+email.Id.String(), nil)
	requireError(t, rec, http.StatusForbidden, apierror.PermissionDenied)
	detail := decode[oapi.CaseEmailDetail](t, call(t, api, staff, http.MethodGet, tenantPath(tenant)+"/case-emails/"+email.Id.String(), nil))
	if detail.Text != "From Alex Example: my hydro bill is wrong." {
		t.Errorf("text = %q", detail.Text)
	}

	// Filing it: on a case that does not exist, refused; on the case,
	// its PDF joins the case and the kept message goes.
	filePath := tenantPath(tenant) + "/case-emails/" + email.Id.String() + "/file"
	requireError(t, call(t, api, staff, http.MethodPost, filePath, map[string]any{"case_number": 9999}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, volunteer, http.MethodPost, filePath, map[string]any{"case_number": kase.Number}), http.StatusForbidden, apierror.PermissionDenied)
	rec = call(t, api, staff, http.MethodPost, filePath, map[string]any{"case_number": kase.Number})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.CaseEmailDetail](t, rec); got.Case == nil || got.Case.Id != kase.Id || got.Text == "" {
		t.Errorf("filed = %+v", got)
	}
	if docs := listDocuments(t, api, staff, tenant, kase.Id); len(docs) != 2 {
		t.Errorf("documents after filing = %d", len(docs))
	}
	if _, err := testFiles.Get(t.Context(), key); err == nil {
		t.Error("the kept message is still in the store")
	}
	requireError(t, call(t, api, staff, http.MethodPost, filePath, map[string]any{"case_number": kase.Number}), http.StatusConflict, apierror.Conflict)
	if got := listEmails(t, api, staff, tenant, "?filed=false"); len(got) != 0 {
		t.Errorf("still waiting = %+v", got)
	}

	// Refused: from a volunteer, from someone not on the team, unproven,
	// and to an address that is no one's.
	before := len(listEmails(t, api, staff, tenant, ""))
	receive(t, r, address, forwarded("volunteer@example.test", address, "Fwd: x"), passed)
	receive(t, r, address, forwarded("alex.example@example.org", address, "Fwd: x"), passed)
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: x"), mailin.Verdicts{SPF: "FAIL", DKIM: "FAIL", DMARC: "FAIL", Virus: "PASS"})
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: x"), mailin.Verdicts{SPF: "PASS", DKIM: "PASS", DMARC: "PASS", Virus: "FAIL"})
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: x"), mailin.Verdicts{SPF: "PASS", DKIM: "GRAY", DMARC: "GRAY", Virus: "PASS"})
	receive(t, r, "nobody-at-all-abc@"+inboundDomain, forwarded("staff@example.test", "x", "Fwd: x"), passed)
	receive(t, r, address[:strings.IndexByte(address, '@')]+"@elsewhere.example", forwarded("staff@example.test", "x", "Fwd: x"), passed)
	if after := len(listEmails(t, api, staff, tenant, "")); after != before {
		t.Errorf("refused email was kept: %d, then %d", before, after)
	}

	// Another tenant's member forwarding here, and this tenant's case
	// number in another tenant's mailbox: not theirs.
	other := newTeam(t, api)
	otherAddress := decode[oapi.CaseMailbox](t, call(t, api, other.people["staff"], http.MethodGet, tenantPath(other.tenant.Id)+"/case-mailbox", nil)).Address
	stranger := newNamedPerson(t, api, "Example Stranger", "stranger@example.test")
	addMember(t, other.tenant.Id, other.people["owner"], stranger, "staff", "active")
	receive(t, r, address, forwarded("stranger@example.test", address, "Fwd: x"), passed)
	receive(t, r, otherAddress, forwarded("stranger@example.test", otherAddress, "Fwd: [Case #"+strconv.FormatInt(kase.Number, 10)+"]"), passed)
	if after := len(listEmails(t, api, staff, tenant, "")); after != before {
		t.Errorf("another tenant's member's email was kept here")
	}
	if got := listEmails(t, api, other.people["staff"], other.tenant.Id, "?filed=false"); len(got) != 1 {
		t.Errorf("the other tenant's email = %+v", got)
	}
	requireError(t, call(t, api, other.people["staff"], http.MethodGet, tenantPath(other.tenant.Id)+"/case-emails/"+email.Id.String(), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodGet, tenantPath(tenant)+"/case-emails?case_id="+uuid.NewString(), nil), http.StatusNotFound, apierror.NotFound)

	// A new address: owners and admins only; the old one stops at once.
	requireError(t, call(t, api, staff, http.MethodPost, tenantPath(tenant)+"/case-mailbox/rotate", nil), http.StatusForbidden, apierror.PermissionDenied)
	rec = call(t, api, admin, http.MethodPost, tenantPath(tenant)+"/case-mailbox/rotate", nil)
	requireStatus(t, rec, http.StatusOK)
	if fresh := decode[oapi.CaseMailbox](t, rec).Address; fresh == address || !strings.HasSuffix(fresh, "@"+inboundDomain) {
		t.Errorf("new address = %q", fresh)
	}
	receive(t, r, address, forwarded("staff@example.test", address, "Fwd: late"), passed)
	if after := len(listEmails(t, api, staff, tenant, "")); after != before {
		t.Errorf("the old address still works")
	}

	// Deleting: owners and admins; the documents made from it stay.
	emailPath := tenantPath(tenant) + "/case-emails/" + email.Id.String()
	requireError(t, call(t, api, staff, http.MethodDelete, emailPath, nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, emailPath, nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, emailPath, nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, admin, http.MethodDelete, emailPath, nil), http.StatusNotFound, apierror.NotFound)
	if docs := listDocuments(t, api, staff, tenant, kase.Id); len(docs) != 2 {
		t.Errorf("documents after deleting the email = %d", len(docs))
	}
}

func hasAction(events []oapi.CaseEvent, action oapi.CaseEventAction) bool {
	for _, e := range events {
		if e.Action == action {
			return true
		}
	}
	return false
}
