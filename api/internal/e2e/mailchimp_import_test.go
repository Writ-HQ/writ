package e2e

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// A fictional audience in the shape of Mailchimp's export (decision
// 0092): someone subscribed with a confirmation time, address and tags,
// someone subscribed with no time, someone unsubscribed who is already in
// Writ, someone cleaned who is already in Writ, and someone who never
// subscribed.
const (
	mcExportHeader = "Email Address,First Name,Last Name,Address,Phone Number,MEMBER_RATING,OPTIN_TIME,OPTIN_IP," +
		"CONFIRM_TIME,CONFIRM_IP,LATITUDE,LONGITUDE,GMTOFF,DSTOFF,TIMEZONE,CC,REGION,LAST_CHANGED,LEID,EUID,NOTES,TAGS"
	mcExportSubscribed = mcExportHeader + "\n" +
		`river@example.test,River,Tremblay,"12 Example St  Unit 3  Ottawa  ON  K1A 0B1  CA",613-555-0110,2,` +
		`2024-03-05 14:02:11,203.0.113.7,2024-03-05 14:05:00,203.0.113.7,45.4,-75.7,-5,-4,America/Toronto,CA,ON,` +
		`2024-03-05 14:05:00,111,aaa,,"""Volunteer"",""Newsletter"""` + "\n" +
		`sky@example.test,Sky,Nguyen,,,2,,,,,,,,,,,,2024-04-01 10:00:00,112,aab,,` + "\n"
	mcExportUnsubscribed = mcExportHeader + ",UNSUB_TIME,UNSUB_CAMPAIGN_TITLE,UNSUB_CAMPAIGN_ID,UNSUB_REASON,UNSUB_REASON_OTHER\n" +
		`jo@example.test,Jo,Leblanc,,,1,2023-01-02 09:00:00,,2023-01-02 09:01:00,,,,,,,,,2024-06-01 08:00:00,113,aac,,,` +
		`2024-06-01 08:00:00,Spring news,abc123,NORMAL,` + "\n"
	mcExportCleaned = mcExportHeader + ",CLEAN_TIME,CLEAN_CAMPAIGN_TITLE,CLEAN_CAMPAIGN_ID\n" +
		`pat@example.test,Pat,Roy,,,1,,,,,,,,,,,,2024-02-01 00:00:00,114,aad,,,2024-02-01 00:00:00,Winter news,def456` + "\n"
	mcExportNonSubscribed = "Email Address,First Name,Last Name,LEID,EUID\nkim@example.test,Kim,Lee,115,aae\n"
)

func mailchimpZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"subscribed_email_audience_export_1a2b.csv":    mcExportSubscribed,
		"unsubscribed_email_audience_export_1a2b.csv":  mcExportUnsubscribed,
		"cleaned_email_audience_export_1a2b.csv":       mcExportCleaned,
		"nonsubscribed_email_audience_export_1a2b.csv": mcExportNonSubscribed,
		"sms/subscribed_sms_audience_export_1a2b.csv":  "SMS Phone Number\n+16135550199\n",
	} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// uploadMailchimp posts a Mailchimp export as Mailchimp's ZIP or one CSV.
func uploadMailchimp(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, data []byte, filename string) *httptest.ResponseRecorder {
	t.Helper()
	path := importsPath(tenantID) + "/mailchimp"
	if filename != "" {
		path += "?filename=" + url.QueryEscape(filename)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+as.token)
	req.Header.Set("X-Request-ID", "req-tenants")
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

// suppressed says whether mailings skip an address in a tenant.
func suppressed(t *testing.T, tenantID uuid.UUID, address string) bool {
	t.Helper()
	var out bool
	err := database.WithSystem(t.Context(), db.App, tenantID, func(tx pgx.Tx) error {
		var err error
		out, err = messaging.Suppressed(t.Context(), tx, tenantID, address)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMailchimpImport(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	volunteer := addTag(t, api, staff, tenant, "Volunteer")
	// Jo is already in Writ and opted in, as an earlier spreadsheet
	// import might have recorded; Mailchimp says Jo unsubscribed.
	jo := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo", "emails": []string{"jo@example.test"}})
	recordConsent(t, api, staff, tenant, jo.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
	pat := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Pat", "emails": []string{"PAT@example.test"}})

	// Step 1: the ZIP, as downloaded. Staff may not import.
	data := mailchimpZip(t)
	requireError(t, uploadMailchimp(t, api, staff, tenant, data, "export.zip"), http.StatusForbidden, apierror.PermissionDenied)
	rec := uploadMailchimp(t, api, admin, tenant, data, "export.zip")
	requireStatus(t, rec, http.StatusCreated)
	imp := decode[oapi.Import](t, rec)
	f := imp.Mailchimp
	if imp.Source != oapi.ImportSourceMailchimp || imp.RowCount != 5 || f == nil || f.Subscribed != 2 || f.Unsubscribed != 1 ||
		f.Cleaned != 1 || f.NonSubscribed != 1 || f.LeftOut != 1 {
		t.Fatalf("uploaded = %+v, %+v", imp, f)
	}
	var mapping []map[string]any
	for _, c := range imp.Columns {
		switch c.Name {
		case "OPTIN_IP", "CONFIRM_IP", "LATITUDE", "LEID", "MEMBER_RATING":
			t.Errorf("%s was kept", c.Name)
		}
		if c.Suggested != nil && *c.Suggested != oapi.ImportTargetIgnore {
			mapping = append(mapping, map[string]any{"column": c.Index, "target": *c.Suggested})
		}
	}
	if len(mapping) != 6 {
		t.Fatalf("suggested = %+v", mapping)
	}

	// Step 2: the check. Consent comes from the file, not one choice.
	checkPath := importPath(tenant, imp.Id) + "/check"
	requireError(t, call(t, api, admin, http.MethodPost, checkPath, map[string]any{
		"mapping": mapping, "options": map[string]any{"consent": map[string]any{"channel": "email", "status": "opted_in"}},
	}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	rec = call(t, api, admin, http.MethodPost, checkPath, map[string]any{"mapping": mapping})
	requireStatus(t, rec, http.StatusOK)
	c := decode[oapi.Import](t, rec).Check
	if c == nil || c.Ok != 5 || c.Duplicates != 2 || c.Mailchimp == nil {
		t.Fatalf("check = %+v", c)
	}
	if got, want := *c.Mailchimp, (oapi.ImportMailchimpCheck{
		OptedIn: 1, NoOptInTime: 1, OptedOut: 1, Suppressed: 1, NotSubscribed: 1, KnownOptedOut: 1, KnownSuppressed: 1,
	}); got != want {
		t.Errorf("Mailchimp counts = %+v, want %+v", got, want)
	}
	if strings.Join(c.NewTags, ",") != "newsletter" || c.AddressesUnread != 0 {
		t.Errorf("new tags = %v, addresses unread = %d", c.NewTags, c.AddressesUnread)
	}

	// Step 3: the commit.
	startWorker(t)
	requireStatus(t, call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/commit", nil), http.StatusAccepted)
	imp = waitForImport(t, api, admin, tenant, imp.Id)
	if imp.Status != oapi.ImportStatusCommitted || *imp.CreatedCount != 3 || *imp.SkippedCount != 2 {
		t.Fatalf("committed = %+v", imp)
	}
	found := func(email string) oapi.Person {
		t.Helper()
		rec := call(t, api, staff, http.MethodPost, peoplePath(tenant)+"/search", map[string]any{"query": email})
		list := decode[oapi.PersonList](t, rec).Data
		if len(list) != 1 {
			t.Fatalf("%s = %d people", email, len(list))
		}
		return list[0]
	}

	// River: opted in at Mailchimp's confirmation time, with the address
	// split and both tags, the missing one made.
	river := found("river@example.test")
	if river.Consent.Email != oapi.OptedIn || river.Household == nil || river.Household.Address.City != "Ottawa" ||
		*river.Household.Address.Region != "ON" || len(river.Tags) != 2 {
		t.Errorf("River = %+v", river)
	}
	hasVolunteer := false
	for _, tag := range river.Tags {
		hasVolunteer = hasVolunteer || tag.Id == volunteer.Id
	}
	if !hasVolunteer {
		t.Errorf("River's tags = %+v", river.Tags)
	}
	h := consentHistory(t, api, staff, tenant, river.Id, "50")
	if len(h) != 1 || h[0].Source != oapi.ConsentSourceMailchimp ||
		!h[0].OccurredAt.Equal(time.Date(2024, 3, 5, 14, 5, 0, 0, time.UTC)) {
		t.Errorf("River's history = %+v", h)
	}
	// Sky had no opt-in time, and Kim never subscribed: no consent.
	for _, email := range []string{"sky@example.test", "kim@example.test"} {
		if p := found(email); p.Consent.Email != oapi.NotAsked {
			t.Errorf("%s = %s", email, p.Consent.Email)
		}
	}
	// Jo, already known and opted in, is opted out now; Pat's address,
	// cleaned in Mailchimp, is suppressed.
	if got := getPerson(t, api, staff, tenant, jo.Id); got.Consent.Email != oapi.OptedOut {
		t.Errorf("Jo = %s", got.Consent.Email)
	}
	if h := consentHistory(t, api, staff, tenant, jo.Id, "50"); h[0].Source != oapi.ConsentSourceMailchimp {
		t.Errorf("Jo's latest change = %+v", h[0])
	}
	if !suppressed(t, tenant, "pat@example.test") || suppressed(t, tenant, "river@example.test") {
		t.Error("the cleaned address is not suppressed, or another is")
	}
	if got := getPerson(t, api, staff, tenant, pat.Id); got.Consent.Email != oapi.NotAsked {
		t.Errorf("Pat's consent changed: %s", got.Consent.Email)
	}

	// Step 4: undo takes away the people made, not the opt-out or the
	// suppression.
	requireStatus(t, call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/undo", nil), http.StatusOK)
	requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, river.Id), nil), http.StatusNotFound, apierror.NotFound)
	if got := getPerson(t, api, staff, tenant, jo.Id); got.Consent.Email != oapi.OptedOut || !suppressed(t, tenant, "pat@example.test") {
		t.Error("the undo took back an opt-out or a suppression")
	}

	for _, e := range eventsAbout(t, tenant, admin, "import") {
		if e.action == "import.committed" && !sameMetadata(e.metadata, map[string]any{
			"created": float64(3), "skipped": float64(2), "erased": float64(0), "source": "mailchimp",
			"opted_in": float64(1), "opted_out": float64(0), "known_opted_out": float64(1), "suppressed": float64(1),
		}) {
			t.Errorf("commit event = %+v", e.metadata)
		}
	}

	t.Run("a lone CSV", func(t *testing.T) {
		rec := uploadMailchimp(t, api, admin, tenant, []byte(mcExportUnsubscribed), "")
		requireStatus(t, rec, http.StatusCreated)
		if f := decode[oapi.Import](t, rec).Mailchimp; f == nil || f.Unsubscribed != 1 {
			t.Errorf("an unsubscribed file = %+v", f)
		}
		rec = uploadMailchimp(t, api, admin, tenant, []byte(mcExportSubscribed), "")
		requireStatus(t, rec, http.StatusCreated)
		if f := decode[oapi.Import](t, rec).Mailchimp; f == nil || f.Unknown != 2 {
			t.Errorf("a file of unknown kind = %+v", f)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		for _, file := range [][]byte{nil, []byte("first,email\nAlex,alex@example.test\n"), []byte("PK\x03\x04broken")} {
			requireError(t, uploadMailchimp(t, api, admin, tenant, file, "x.csv"), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		}
		owner := tm.people["owner"]
		campaign := createTenantOfKind(t, api, owner, "Example Campaign", oapi.TenantKindCampaign)
		office := imports.OfficeExportMarker + "\n" + mcExportNonSubscribed
		requireError(t, uploadMailchimp(t, api, owner, campaign.Id, []byte(office), "nonsubscribed.csv"),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
		// Another tenant sees none of it.
		requireError(t, call(t, api, owner, http.MethodGet, importPath(campaign.Id, imp.Id), nil), http.StatusNotFound, apierror.NotFound)
	})
}
