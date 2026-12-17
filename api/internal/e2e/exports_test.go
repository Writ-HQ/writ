package e2e

import (
	"bytes"
	"encoding/csv"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/files"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func exportsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/exports"
}

func exportPath(tenantID, exportID uuid.UUID) string {
	return exportsPath(tenantID) + "/" + exportID.String()
}

// askForExport asks for an export and returns it, still preparing.
func askForExport(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Export {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, exportsPath(tenantID), body)
	requireStatus(t, rec, http.StatusAccepted)
	e := decode[oapi.Export](t, rec)
	if e.Status != oapi.ExportStatusPreparing || e.CreatedBy != as.id || e.PeopleCount != nil || e.ExpiresAt != nil {
		t.Fatalf("asked for = %+v", e)
	}
	return e
}

// waitForExport reads an export until it has left preparing.
func waitForExport(t *testing.T, api http.Handler, as person, tenantID, exportID uuid.UUID) oapi.Export {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		rec := call(t, api, as, http.MethodGet, exportPath(tenantID, exportID), nil)
		requireStatus(t, rec, http.StatusOK)
		e := decode[oapi.Export](t, rec)
		if e.Status != oapi.ExportStatusPreparing {
			return e
		}
		if time.Now().After(deadline) {
			t.Fatal("the export is still preparing")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// download gets an export's file: the API answers with a link, which
// linkStore makes, and the file is read from where the link points.
func download(t *testing.T, api http.Handler, as person, tenantID, exportID uuid.UUID) *bytes.Buffer {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, exportPath(tenantID, exportID)+"/file", nil)
	requireStatus(t, rec, http.StatusSeeOther)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers = %v", rec.Header())
	}
	link, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || link.Host != linkHost {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	key := strings.TrimPrefix(link.Path, "/")
	if key != files.ExportKey(tenantID, exportID) || link.Query().Get("ttl") != "5m0s" ||
		!strings.HasPrefix(link.Query().Get("filename"), "writ-") {
		t.Errorf("link = %s", link)
	}
	file, err := testFiles.Get(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewBuffer(file)
}

// records parses a downloaded file, without its byte order mark and
// marker line.
func records(t *testing.T, file []byte) [][]string {
	t.Helper()
	file = bytes.TrimPrefix(file, []byte("\xef\xbb\xbf"))
	file = bytes.TrimPrefix(file, []byte(imports.OfficeExportMarker+"\n"))
	out, err := csv.NewReader(bytes.NewReader(file)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// inTenantQuery reads one row inside the tenant as one of its members.
func inTenantQuery(t *testing.T, tenantID uuid.UUID, p person, sql string, args []any, dest ...any) {
	t.Helper()
	err := database.WithTenant(t.Context(), db.App, tenantID, p.id, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), sql, args...).Scan(dest...)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func TestExportPeople(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	housing := addTag(t, api, staff, tenant, "Housing")
	ward := addField(t, api, admin, tenant, map[string]any{"label": "Ward", "kind": "text"})
	elise := addPerson(t, api, staff, tenant, map[string]any{
		"first_name": "Élise", "last_name": "Côté", "language": "fr",
		"emails": []string{"elise@example.test", "e.cote@example.test"},
		"phones": []map[string]any{{"number": "613-555-0101", "kind": "mobile"}},
		"address": map[string]any{
			"line1": "1 Example St", "city": "Gatineau", "region": "QC", "postal_code": "J8X 0A1",
		},
		"tag_ids": []uuid.UUID{housing.Id},
		"fields":  map[string]any{ward.Id.String(): "Ward 7"},
	})
	recordConsent(t, api, staff, tenant, elise.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Okafor", "language": "en"})

	// Only owners and admins export.
	for _, p := range []person{staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodPost, exportsPath(tenant), map[string]any{}), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodGet, exportsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	}
	requireError(t, call(t, api, admin, http.MethodPost, exportsPath(tenant), map[string]any{"language": "de"}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Everyone, in English.
	e := askForExport(t, api, admin, tenant, map[string]any{"language": "en"})
	e = waitForExport(t, api, admin, tenant, e.Id)
	if e.Status != oapi.ExportStatusReady || e.PeopleCount == nil || *e.PeopleCount != 2 || e.ListId != nil ||
		e.ExpiresAt == nil || e.ReadyAt == nil || e.ExpiresAt.Sub(*e.ReadyAt) != 24*time.Hour {
		t.Fatalf("ready = %+v", e)
	}
	// Only the person who asked may download it.
	requireError(t, call(t, api, owner, http.MethodGet, exportPath(tenant, e.Id)+"/file", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodGet, exportPath(tenant, e.Id)+"/file", nil), http.StatusForbidden, apierror.PermissionDenied)
	file := download(t, api, admin, tenant, e.Id).Bytes()
	if !bytes.HasPrefix(file, []byte("\xef\xbb\xbf"+imports.OfficeExportMarker+"\n")) {
		t.Errorf("an office's file starts %q", file[:min(40, len(file))])
	}
	rows := records(t, file)
	header := strings.Join(rows[0], "|")
	if header != "First name|Last name|Email|Email 2|Phone|Language|Address|Address 2|City|Province|Postal code|Country|Tags|Organisations|"+
		"Email consent|Text message consent|Phone consent|Mail consent|Ward" {
		t.Errorf("header = %s", header)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %q", rows)
	}
	// People are in list order: Côté, then Okafor.
	if got := strings.Join(rows[1], "|"); got != "Élise|Côté|elise@example.test|e.cote@example.test|'+16135550101|French|"+
		"1 Example St||Gatineau|QC|J8X 0A1|CA|Housing||Yes||||Ward 7" {
		t.Errorf("Élise = %s", got)
	}
	if rows[2][0] != "Sam" || rows[2][5] != "English" {
		t.Errorf("Sam = %q", rows[2])
	}
	// Every member who may export sees every export.
	rec := call(t, api, owner, http.MethodGet, exportsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.ExportPage](t, rec); len(page.Data) != 1 || page.Data[0].Id != e.Id {
		t.Errorf("exports = %+v", page)
	}
	// Asking and downloading are in the audit log; the file never is.
	var requested, downloaded int
	for _, a := range auditActions(t, tenant, owner) {
		if strings.Contains(a, "Élise") || strings.Contains(a, "elise@") {
			t.Errorf("personal data in the audit log: %s", a)
		}
		switch {
		case strings.HasPrefix(a, "export.requested by "+admin.id.String()):
			requested++
		case strings.HasPrefix(a, "export.downloaded by "+admin.id.String()):
			downloaded++
		}
	}
	if requested != 1 || downloaded != 1 {
		t.Errorf("audit: %d requested, %d downloaded", requested, downloaded)
	}

	// The office can import its own file again: the marker goes, and every
	// column it knows is matched.
	rec = uploadCSV(t, api, admin, tenant, string(file))
	requireStatus(t, rec, http.StatusCreated)
	imp := decode[oapi.Import](t, rec)
	want := []string{"first_name", "last_name", "email", "email", "phone", "language", "line1", "line2", "city", "region",
		"postal_code", "country", "tags", "", "", "", "", "", ""}
	if imp.RowCount != 2 || len(imp.Columns) != len(want) {
		t.Fatalf("re-import = %+v", imp)
	}
	for i, c := range imp.Columns {
		got := ""
		if c.Suggested != nil {
			got = string(*c.Suggested)
		}
		if got != want[i] {
			t.Errorf("column %d (%s) suggests %q, want %q", i, c.Name, got, want[i])
		}
	}
	// A campaign refuses it (decision 0008).
	campaign := createTenant(t, api, owner, "Example Campaign")
	requireError(t, uploadCSV(t, api, owner, campaign.Id, string(file)), http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// A list, in French.
	french := makeList(t, api, admin, tenant, "French speakers", map[string]any{"language": "fr"})
	e = askForExport(t, api, admin, tenant, map[string]any{"list_id": french.Id, "language": "fr"})
	e = waitForExport(t, api, admin, tenant, e.Id)
	if e.Status != oapi.ExportStatusReady || *e.PeopleCount != 1 || e.ListId == nil || *e.ListId != french.Id ||
		e.Language != oapi.LocaleFr {
		t.Fatalf("list export = %+v", e)
	}
	rows = records(t, download(t, api, admin, tenant, e.Id).Bytes())
	if len(rows) != 2 || rows[0][0] != "Prénom" || rows[0][13] != "Organisations" || rows[0][14] != "Consentement courriel" || rows[1][0] != "Élise" ||
		rows[1][5] != "Français" || rows[1][14] != "Oui" {
		t.Errorf("French list = %q", rows)
	}

	// A deleted list, or another tenant's, cannot be exported.
	requireStatus(t, call(t, api, admin, http.MethodDelete, listPath(tenant, french.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, admin, http.MethodPost, exportsPath(tenant), map[string]any{"list_id": french.Id}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, admin, http.MethodPost, exportsPath(tenant), map[string]any{"list_id": uuid.New()}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Without a language, the caller's own; a campaign's file has no
	// marker.
	e = askForExport(t, api, owner, campaign.Id, map[string]any{})
	e = waitForExport(t, api, owner, campaign.Id, e.Id)
	if e.Language != oapi.LocaleEn || *e.PeopleCount != 0 {
		t.Errorf("campaign export = %+v", e)
	}
	if file := download(t, api, owner, campaign.Id, e.Id).Bytes(); bytes.Contains(file, []byte(imports.OfficeExportMarker)) {
		t.Error("a campaign's file has the office marker")
	}
	// Another tenant's export is not found.
	requireError(t, call(t, api, owner, http.MethodGet, exportPath(tenant, e.Id), nil), http.StatusNotFound, apierror.NotFound)
}

func TestExportExpires(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	admin, tenant := tm.people["admin"], tm.tenant.Id
	e := askForExport(t, api, admin, tenant, map[string]any{})
	e = waitForExport(t, api, admin, tenant, e.Id)
	if e.Status != oapi.ExportStatusReady {
		t.Fatalf("export = %+v", e)
	}
	// Its time is up: it reads as expired at once, and the file is gone.
	inTenantAs(t, tenant, admin, "UPDATE exports SET expires_at = now() - interval '1 second' WHERE id = $1", e.Id)
	rec := call(t, api, admin, http.MethodGet, exportPath(tenant, e.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Export](t, rec); got.Status != oapi.ExportStatusExpired {
		t.Errorf("status = %s, want expired", got.Status)
	}
	requireError(t, call(t, api, admin, http.MethodGet, exportPath(tenant, e.Id)+"/file", nil), http.StatusConflict, apierror.Conflict)
	// The expiry job, scheduled for 24 hours on, empties the file when
	// it runs.
	inTenantAs(t, tenant, admin, "UPDATE river.river_job SET scheduled_at = now() WHERE kind = 'export.expire' AND args->>'export_id' = $1",
		e.Id.String())
	deadline := time.Now().Add(30 * time.Second)
	for {
		var emptied bool
		inTenantQuery(t, tenant, admin, "SELECT status = 'expired' AND file_key IS NULL FROM exports WHERE id = $1", []any{e.Id}, &emptied)
		_, err := testFiles.Get(t.Context(), files.ExportKey(tenant, e.Id))
		if emptied && errors.Is(err, files.ErrNotFound) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the file was not emptied")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestExportDownloadFromAFolder: with files in a folder (FILES_DIR, in
// development) there are no links, and the API sends the file itself.
func TestExportDownloadFromAFolder(t *testing.T) {
	api := newAPIFull(t, auth.Options{}, tenants.Options{}, testFiles)
	startWorker(t)
	tm := newTeam(t, api)
	admin, tenant := tm.people["admin"], tm.tenant.Id
	addPerson(t, api, admin, tenant, map[string]any{"first_name": "Sam", "last_name": "Okafor", "language": "en"})
	e := askForExport(t, api, admin, tenant, map[string]any{})
	if e = waitForExport(t, api, admin, tenant, e.Id); e.Status != oapi.ExportStatusReady {
		t.Fatalf("export = %+v", e)
	}
	rec := call(t, api, admin, http.MethodGet, exportPath(tenant, e.Id)+"/file", nil)
	requireStatus(t, rec, http.StatusOK)
	if rec.Header().Get("Content-Type") != "text/csv" || rec.Header().Get("Cache-Control") != "no-store" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="writ-people-`+e.CreatedAt.UTC().Format("2006-01-02")+`.csv"` {
		t.Errorf("headers = %v", rec.Header())
	}
	if rows := records(t, rec.Body.Bytes()); len(rows) != 2 || rows[1][0] != "Sam" {
		t.Errorf("rows = %q", rows)
	}
	// The download is recorded, as one by link is.
	var n int
	inTenantQuery(t, tenant, admin, "SELECT count(*) FROM audit_log WHERE action = 'export.downloaded' AND entity_id = $1", []any{e.Id}, &n)
	if n != 1 {
		t.Errorf("%d download events", n)
	}
	// A file gone from the folder cannot be downloaded.
	if err := testFiles.Delete(t.Context(), files.ExportKey(tenant, e.Id)); err != nil {
		t.Fatal(err)
	}
	requireError(t, call(t, api, admin, http.MethodGet, exportPath(tenant, e.Id)+"/file", nil), http.StatusConflict, apierror.Conflict)
}

func TestExportForSomeoneNoLongerAnAdmin(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, owner, tenant := tm.people["admin"], tm.people["owner"], tm.tenant.Id
	e := askForExport(t, api, admin, tenant, map[string]any{})
	// The admin becomes staff before the job runs.
	requireStatus(t, call(t, api, owner, http.MethodPatch, memberPath(tenant, tm.ids["admin"]), map[string]any{"role": "staff"}), http.StatusOK)
	startWorker(t)
	e = waitForExport(t, api, owner, tenant, e.Id)
	if e.Status != oapi.ExportStatusFailed || e.Failure == nil || *e.Failure != oapi.ExportFailureNotAllowed || e.PeopleCount != nil {
		t.Errorf("export = %+v", e)
	}
}
