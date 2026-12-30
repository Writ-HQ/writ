package e2e

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/billing"
	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/exports"
	"github.com/Writ-HQ/writ/api/internal/forms"
	"github.com/Writ-HQ/writ/api/internal/gatherings"
	"github.com/Writ-HQ/writ/api/internal/imports"
	"github.com/Writ-HQ/writ/api/internal/jobs"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/payments"
	"github.com/Writ-HQ/writ/api/internal/petitions"
	"github.com/Writ-HQ/writ/api/internal/shifts"
	"github.com/Writ-HQ/writ/api/internal/social"
	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

func importsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/imports"
}

func importPath(tenantID, importID uuid.UUID) string {
	return importsPath(tenantID) + "/" + importID.String()
}

// uploadCSV posts a file as text/csv.
func uploadCSV(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, file string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, importsPath(tenantID), strings.NewReader(file))
	req.Header.Set("Content-Type", "text/csv")
	req.Header.Set("Authorization", "Bearer "+as.token)
	req.Header.Set("X-Request-ID", "req-tenants")
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec
}

// startWorker works background jobs, as cmd/worker does, until the test
// ends.
func startWorker(t *testing.T) {
	t.Helper()
	startMailWorker(t)
}

// startMailWorker is startWorker, and returns the outbox its mail goes to.
func startMailWorker(t *testing.T) *outbox {
	t.Helper()
	box := &outbox{}
	workers := river.NewWorkers()
	river.AddWorker(workers, &imports.CommitWorker{DB: db.App, ErasureKey: testErasureKey, Files: testFiles})
	river.AddWorker(workers, &exports.PrepareWorker{DB: db.App, Files: testFiles})
	river.AddWorker(workers, &exports.ExpireWorker{DB: db.App, Files: testFiles})
	river.AddWorker(workers, &messaging.SendWorker{DB: db.App, Mailer: box.mailer(), Files: testFiles})
	river.AddWorker(workers, &messaging.ScheduledSendWorker{DB: db.App})
	river.AddWorker(workers, &messaging.TestDecideWorker{DB: db.App})
	river.AddWorker(workers, &messaging.TestWorker{DB: db.App, Mailer: box.mailer(), Files: testFiles})
	river.AddWorker(workers, &forms.LinkWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &shifts.LinkWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &petitions.LinkWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &gatherings.LinkWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &gatherings.NoticeWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &gatherings.CancelledWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &gatherings.RemindersWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &messaging.InvitationWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &messaging.WorkspaceInvitationWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &messaging.ReviewNoticeWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &messaging.WelcomeWorker{DB: db.App, Mailer: box.mailer()})
	river.AddWorker(workers, &messaging.DomainPrepareWorker{DomainWorkers: domainWorkers()})
	river.AddWorker(workers, &messaging.DomainDeleteWorker{DomainWorkers: domainWorkers()})
	river.AddWorker(workers, &messaging.DomainBrokenWorker{DB: db.App, Mailer: box.mailer()})
	// As the worker: a paid membership link adds a term (decision 0062).
	members := memberships.NewService(db.App, nil, webhooks.NewService(db.App, inserter(t), testWebhookSealer(t), true))
	paymentService := payments.NewService(db.App, inserter(t), payments.Options{Provider: testPayments, Sealer: testPaymentSealer})
	paymentService.WhenPaid(members.OnPaid)
	river.AddWorker(workers, &payments.CheckWorker{Service: paymentService})
	river.AddWorker(workers, &payments.SubscribeWorker{Service: paymentService})
	river.AddWorker(workers, &payments.StopWorker{Service: paymentService})
	river.AddWorker(workers, &payments.RenewalsWorker{Service: paymentService})
	river.AddWorker(workers, &billing.SyncWorker{DB: db.App, Provider: testBilling, Plans: testBillingPlans})
	river.AddWorker(workers, &billing.TransactionWorker{DB: db.App, Provider: testBilling, Plans: testBillingPlans})
	river.AddWorker(workers, &social.ReplyWorker{DB: db.App, Meta: testMeta, Sealer: testSealer(t)})
	river.AddWorker(workers, &social.ProfileWorker{DB: db.App, Meta: testMeta, Sealer: testSealer(t)})
	river.AddWorker(workers, &social.CommentReplyWorker{DB: db.App, Meta: testMeta, Sealer: testSealer(t)})
	river.AddWorker(workers, &social.ModerateWorker{DB: db.App, Meta: testMeta, Sealer: testSealer(t)})
	river.AddWorker(workers, &social.PublishWorker{DB: db.App, Meta: testMeta, Sealer: testSealer(t), Files: linkStore{testFiles}})
	river.AddWorker(workers, &social.UnsubscribeWorker{DB: db.App, Meta: testMeta})
	river.AddWorker(workers, &social.HistoryWorker{DB: db.App, Meta: testMeta, Sealer: testSealer(t)})
	river.AddWorker(workers, &webhooks.DeliverWorker{DB: db.App, Sealer: testWebhookSealer(t), AllowPrivate: true})
	client, err := jobs.NewWorker(db.App, workers, 2, slog.New(slog.DiscardHandler), errreport.Nop{})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = client.Stop(ctx)
	})
	return box
}

// waitForImport reads an import until it has left committing.
func waitForImport(t *testing.T, api http.Handler, as person, tenantID, importID uuid.UUID) oapi.Import {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		rec := call(t, api, as, http.MethodGet, importPath(tenantID, importID), nil)
		requireStatus(t, rec, http.StatusOK)
		imp := decode[oapi.Import](t, rec)
		if imp.Status != oapi.ImportStatusCommitting {
			return imp
		}
		if time.Now().After(deadline) {
			t.Fatal("the import is still committing")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A spreadsheet as a French-speaking office might save it: semicolons,
// French headers, a column Writ does not know, a bad row and someone
// already known.
const officeSheet = "Prénom;Nom;Courriel;Téléphone;Langue;Adresse;Ville;Province;Code postal;Quartier\n" +
	"Élise;Côté;elise@example.test;613-555-0101;Français;1 Example St;Gatineau;Québec;J8X 0A1;Ward 7\n" +
	"Sam;Okafor;sam@example.test;;English;;;;;\n" +
	";;not-an-email;;;;;;;\n" +
	"Alex;Moreau;ALEX@example.test;;;;;;;\n"

func TestImportPeople(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	housing := addTag(t, api, staff, tenant, "Housing")
	ward := addField(t, api, admin, tenant, map[string]any{"label": "Ward", "kind": "text"})
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "emails": []string{"alex@example.test"}})

	// Step 1: upload. Staff may not import.
	requireError(t, uploadCSV(t, api, staff, tenant, officeSheet), http.StatusForbidden, apierror.PermissionDenied)
	rec := uploadCSV(t, api, admin, tenant, officeSheet)
	requireStatus(t, rec, http.StatusCreated)
	imp := decode[oapi.Import](t, rec)
	if imp.Status != oapi.ImportStatusUploaded || imp.RowCount != 4 || len(imp.Columns) != 10 || imp.Check != nil {
		t.Fatalf("uploaded = %+v", imp)
	}
	want := []string{"first_name", "last_name", "email", "phone", "language", "line1", "city", "region", "postal_code", ""}
	for i, c := range imp.Columns {
		got := ""
		if c.Suggested != nil {
			got = string(*c.Suggested)
		}
		if got != want[i] {
			t.Errorf("column %d (%s) suggests %q, want %q", i, c.Name, got, want[i])
		}
	}
	// Committing before a check is the wrong step.
	requireError(t, call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/commit", nil), http.StatusConflict, apierror.Conflict)

	// Step 2: check, with the suggestions and the unknown column as a field.
	var mapping []map[string]any
	for i, target := range want {
		if target != "" {
			mapping = append(mapping, map[string]any{"column": i, "target": target})
		}
	}
	mapping = append(mapping, map[string]any{"column": 9, "target": "field", "field_id": ward.Id})
	body := map[string]any{"mapping": mapping, "options": map[string]any{
		"tag_ids": []uuid.UUID{housing.Id}, "consent": map[string]any{"channel": "email", "status": "opted_in"}, "on_duplicate": "skip",
	}}
	rec = call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/check", body)
	requireStatus(t, rec, http.StatusOK)
	imp = decode[oapi.Import](t, rec)
	c := imp.Check
	if imp.Status != oapi.ImportStatusChecked || c == nil || c.Ok != 3 || c.Errors != 1 || c.Duplicates != 1 || len(c.Preview) != 3 {
		t.Fatalf("check = %+v", c)
	}
	if p := c.Problems; len(p) != 1 || p[0].Row != 3 || p[0].Target != "email" || strings.Contains(p[0].Message, "not-an-email") {
		t.Errorf("problems = %+v", p)
	}
	if first := c.Preview[0]; first.FirstName != "Élise" || first.City != "Gatineau" || first.Language != oapi.PersonLanguageFr ||
		len(first.Phones) != 1 || first.Phones[0] != "+16135550101" {
		t.Errorf("preview = %+v", first)
	}

	// Step 3: commit, worked in the background.
	startWorker(t)
	rec = call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/commit", nil)
	requireStatus(t, rec, http.StatusAccepted)
	if decode[oapi.Import](t, rec).Status != oapi.ImportStatusCommitting {
		t.Error("the commit did not start")
	}
	imp = waitForImport(t, api, admin, tenant, imp.Id)
	if imp.Status != oapi.ImportStatusCommitted || *imp.CreatedCount != 2 || *imp.SkippedCount != 2 || imp.CommittedAt == nil {
		t.Fatalf("committed = %+v", imp)
	}
	found := search(t, api, staff, tenant, map[string]any{"query": "elise@example"})
	if len(found) != 1 {
		t.Fatalf("Élise = %v", found)
	}
	rec = call(t, api, staff, http.MethodPost, peoplePath(tenant)+"/search", map[string]any{"query": "elise@example"})
	elise := decode[oapi.PersonList](t, rec).Data[0]
	if elise.LastName != "Côté" || elise.Language != oapi.PersonLanguageFr || elise.Household == nil ||
		*elise.Household.Address.Region != "QC" || *elise.Household.Address.PostalCode != "J8X 0A1" ||
		len(elise.Tags) != 1 || elise.Tags[0].Id != housing.Id || elise.Consent.Email != oapi.OptedIn ||
		elise.Fields[ward.Id.String()] != "Ward 7" {
		t.Errorf("Élise = %+v", elise)
	}
	if got := search(t, api, staff, tenant, map[string]any{"query": "alex@example"}); len(got) != 1 {
		t.Errorf("the known person was imported again: %v", got)
	}
	// Checking again after the commit is the wrong step.
	requireError(t, call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/check", body), http.StatusConflict, apierror.Conflict)

	// Step 4: undo the whole import. The known person stays.
	rec = call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/undo", nil)
	requireStatus(t, rec, http.StatusOK)
	if undone := decode[oapi.Import](t, rec); undone.Status != oapi.ImportStatusUndone || *undone.UndoneCount != 2 {
		t.Errorf("undone = %+v", undone)
	}
	requireError(t, call(t, api, staff, http.MethodGet, personPath(tenant, elise.Id), nil), http.StatusNotFound, apierror.NotFound)
	getPerson(t, api, staff, tenant, alex.Id)
	requireError(t, call(t, api, admin, http.MethodPost, importPath(tenant, imp.Id)+"/undo", nil), http.StatusConflict, apierror.Conflict)

	var actions []string
	for _, e := range eventsAbout(t, tenant, admin, "import") {
		actions = append(actions, e.action)
		switch e.action {
		case "import.committed":
			if !sameMetadata(e.metadata, map[string]any{"created": float64(2), "skipped": float64(2), "erased": float64(0)}) {
				t.Errorf("commit event = %+v", e)
			}
		case "import.undone":
			if !sameMetadata(e.metadata, map[string]any{"people": float64(2), "kept": float64(0)}) {
				t.Errorf("undo event = %+v", e)
			}
		}
	}
	if strings.Join(actions, ",") != "import.committed,import.undone" {
		t.Errorf("audit events = %v", actions)
	}

	t.Run("creating duplicates when asked", func(t *testing.T) {
		rec := uploadCSV(t, api, admin, tenant, "first,email\nAlex,alex@example.test\n")
		requireStatus(t, rec, http.StatusCreated)
		id := decode[oapi.Import](t, rec).Id
		requireStatus(t, call(t, api, admin, http.MethodPost, importPath(tenant, id)+"/check", map[string]any{
			"mapping": []map[string]any{{"column": 0, "target": "first_name"}, {"column": 1, "target": "email"}},
			"options": map[string]any{"on_duplicate": "create"},
		}), http.StatusOK)
		requireStatus(t, call(t, api, admin, http.MethodPost, importPath(tenant, id)+"/commit", nil), http.StatusAccepted)
		if done := waitForImport(t, api, admin, tenant, id); *done.CreatedCount != 1 {
			t.Errorf("created = %d", *done.CreatedCount)
		}
		if got := search(t, api, staff, tenant, map[string]any{"query": "alex@example"}); len(got) != 2 {
			t.Errorf("Alex records = %v", got)
		}
	})
}

// Many files hold only a city: the person comes in, without an address,
// and the check counts it.
func TestImportLeavesOutIncompleteAddresses(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	admin, tenant := tm.people["admin"], tm.tenant.Id
	rec := uploadCSV(t, api, admin, tenant, "first,street,city,province,postal\n"+
		"Alex,,Ottawa,,\n"+ // no street
		"Blake,1 Example St,,ON,\n"+ // no city
		"Casey,1 Example St,Ottawa,,\n"+ // no province
		"Devon,1 Example St,Ottawa,ON,\n"+
		"Emery,1 Example St,Ottawa,ON,not-a-code\n")
	requireStatus(t, rec, http.StatusCreated)
	id := decode[oapi.Import](t, rec).Id
	var mapping []map[string]any
	for i, target := range []string{"first_name", "line1", "city", "region", "postal_code"} {
		mapping = append(mapping, map[string]any{"column": i, "target": target})
	}
	rec = call(t, api, admin, http.MethodPost, importPath(tenant, id)+"/check", map[string]any{"mapping": mapping})
	requireStatus(t, rec, http.StatusOK)
	c := decode[oapi.Import](t, rec).Check
	// An address that is complete but wrong is still a problem to fix.
	if c == nil || c.Ok != 4 || c.AddressesUnread != 3 || c.Errors != 1 || len(c.Problems) != 1 || c.Problems[0].Row != 5 || c.Problems[0].Target != "postal_code" {
		t.Fatalf("check = %+v", c)
	}
	requireStatus(t, call(t, api, admin, http.MethodPost, importPath(tenant, id)+"/commit", nil), http.StatusAccepted)
	if imp := waitForImport(t, api, admin, tenant, id); imp.Status != oapi.ImportStatusCommitted {
		t.Errorf("import = %+v", imp)
	}
}

func TestImportValidation(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin := tm.people["admin"]
	tenant := tm.tenant.Id

	for _, file := range []string{"", "first,last\n", strings.Repeat("x", imports.MaxFileBytes+1)} {
		requireError(t, uploadCSV(t, api, admin, tenant, file), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}
	rec := uploadCSV(t, api, admin, tenant, "first,email\nAlex,alex@example.test\n")
	requireStatus(t, rec, http.StatusCreated)
	id := decode[oapi.Import](t, rec).Id
	for _, body := range []map[string]any{
		{"mapping": []map[string]any{}},
		{"mapping": []map[string]any{{"column": 7, "target": "first_name"}}},
		{"mapping": []map[string]any{{"column": 0, "target": "city"}}},
		{"mapping": []map[string]any{{"column": 0, "target": "first_name"}}, "options": map[string]any{"tag_ids": []uuid.UUID{uuid.New()}}},
		{"mapping": []map[string]any{{"column": 0, "target": "first_name"}}, "options": map[string]any{"on_duplicate": "merge"}},
		{"mapping": []map[string]any{{"column": 0, "target": "field", "field_id": uuid.New()}, {"column": 1, "target": "email"}}},
	} {
		requireError(t, call(t, api, admin, http.MethodPost, importPath(tenant, id)+"/check", body),
			http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}
	requireError(t, call(t, api, admin, http.MethodGet, importPath(tenant, uuid.New()), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, tm.people["volunteer"], http.MethodGet, importsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)

	rec = call(t, api, admin, http.MethodGet, importsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.ImportPage](t, rec); len(page.Data) != 1 || page.Data[0].Id != id {
		t.Errorf("imports = %+v", page.Data)
	}

	// Another tenant sees none of it.
	owner := tm.people["owner"]
	campaign := createTenant(t, api, owner, "Example Campaign")
	requireError(t, call(t, api, owner, http.MethodGet, importPath(campaign.Id, id), nil), http.StatusNotFound, apierror.NotFound)
}

// Office data never reaches a campaign through a spreadsheet (decision
// 0008): a campaign refuses a file exported from an office.
func TestOfficeExportsStayOutOfCampaigns(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api) // an office
	owner := tm.people["owner"]
	campaign := createTenant(t, api, owner, "Example Campaign")
	file := imports.OfficeExportMarker + "\nfirst,email\nAlex,alex@example.test\n"

	body := requireError(t, uploadCSV(t, api, owner, campaign.Id, file), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if body.Details == nil || *(*body.Details)[0].Field != "file" {
		t.Errorf("details = %+v", body.Details)
	}
	requireStatus(t, uploadCSV(t, api, owner, tm.tenant.Id, file), http.StatusCreated)
}
