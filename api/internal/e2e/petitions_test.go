package e2e

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func petitionsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/petitions"
}

func petitionPath(tenantID, id uuid.UUID) string {
	return petitionsPath(tenantID) + "/" + id.String()
}

func petitionBody(title string) map[string]any {
	return map[string]any{
		"title_en": title, "statement_en": "We ask the town council to keep the Example Street library open on weekends.",
		"addressed_to": "Example Town Council",
	}
}

func addPetition(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Petition {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, petitionsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Petition](t, rec)
}

func openPetition(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.Petition {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, petitionPath(tenantID, id)+"/open", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Petition](t, rec)
}

func getPetition(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.Petition {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, petitionPath(tenantID, id), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Petition](t, rec)
}

func petitionSignatures(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) []oapi.PetitionSignature {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, petitionPath(tenantID, id)+"/signatures", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.PetitionSignaturePage](t, rec).Data
}

var petitionConfirmLink = regexp.MustCompile(`https://app\.example\.test/(en|fr)/petitions/confirm\?token=([A-Za-z0-9_-]+)`)

func publicPetition(t *testing.T, api http.Handler, key string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodGet, "/v1/petition?"+url.Values{"key": {key}}.Encode(), nil)
}

func signPetition(t *testing.T, api http.Handler, key string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodPost, "/v1/petition/sign?"+url.Values{"key": {key}}.Encode(), body)
}

func confirmSignature(t *testing.T, api http.Handler, method, token string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, method, "/v1/petition/confirm?"+url.Values{"token": {token}}.Encode(), nil)
}

func TestPetitions(t *testing.T) {
	api := newAPI(t, auth.Options{})

	// An office has no petitions: the operations are not there.
	office := newTeam(t, api)
	requireError(t, call(t, api, office.people["owner"], http.MethodGet, petitionsPath(office.tenant.Id), nil), http.StatusNotFound, apierror.NotFound)

	tm := newTeamOfKind(t, api, "Example Campaign", oapi.TenantKindCampaign)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	if !slicesContain(tm.tenant.Packs, oapi.PackPetitions) {
		t.Errorf("a campaign's packs = %v", tm.tenant.Packs)
	}

	// Staff write petitions; volunteers see none. What is checked.
	requireError(t, call(t, api, volunteer, http.MethodGet, petitionsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPost, petitionsPath(tenant), petitionBody("x")), http.StatusForbidden, apierror.PermissionDenied)
	tag := addTag(t, api, admin, tenant, "Library")
	for field, body := range map[string]map[string]any{
		"title_en":     with(petitionBody("x"), map[string]any{"title_en": " "}),
		"statement_en": with(petitionBody("x"), map[string]any{"statement_en": strings.Repeat("a", 8001)}),
		"addressed_to": with(petitionBody("x"), map[string]any{"addressed_to": "Town\ncouncil"}),
		"goal":         with(petitionBody("x"), map[string]any{"goal": 0}),
		"tag_ids":      with(petitionBody("x"), map[string]any{"tag_ids": []uuid.UUID{uuid.New()}}),
	} {
		body := requireError(t, call(t, api, staff, http.MethodPost, petitionsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, body.Details)
		}
	}
	p := addPetition(t, api, staff, tenant, with(petitionBody(" Keep the library open "), map[string]any{
		"title_fr": "Gardons la bibliothèque ouverte", "goal": 500, "tag_ids": []uuid.UUID{tag.Id, tag.Id},
	}))
	if p.Status != oapi.PetitionStatusDraft || p.TitleEn == nil || *p.TitleEn != "Keep the library open" || !p.ShowCount || p.Goal == nil ||
		*p.Goal != 500 || len(p.TagIds) != 1 || p.Signatures != 0 || len(p.PublicKey) != 12 {
		t.Errorf("petition = %+v", p)
	}

	// Opening is owners' and admins'; it needs a statement in each
	// language with a title, and the workspace's mail settings.
	requireError(t, call(t, api, staff, http.MethodPost, petitionPath(tenant, p.Id)+"/open", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPost, petitionPath(tenant, p.Id)+"/open", nil), http.StatusConflict, apierror.Conflict)
	rec := call(t, api, staff, http.MethodPut, petitionPath(tenant, p.Id), with(petitionBody("Keep the library open"), map[string]any{
		"title_fr": "Gardons la bibliothèque ouverte", "statement_fr": "Nous demandons au conseil de garder la bibliothèque ouverte.",
		"goal": 500, "tag_ids": []uuid.UUID{tag.Id},
	}))
	requireStatus(t, rec, http.StatusOK)
	requireError(t, call(t, api, admin, http.MethodPost, petitionPath(tenant, p.Id)+"/open", nil), http.StatusConflict, apierror.MailSettingsRequired)
	putMailSettings(t, api, admin, tenant)
	requireError(t, call(t, api, admin, http.MethodPost, petitionPath(tenant, p.Id)+"/close", nil), http.StatusConflict, apierror.Conflict)
	opened := openPetition(t, api, admin, tenant, p.Id)
	if opened.Status != oapi.PetitionStatusOpen || opened.OpenedAt == nil {
		t.Errorf("opened = %+v", opened)
	}
	// Opening again changes nothing.
	openPetition(t, api, admin, tenant, p.Id)

	// The list filters by status; an open petition past its closing time
	// is closed.
	past := addPetition(t, api, staff, tenant, petitionBody("An old one"))
	openPetition(t, api, owner, tenant, past.Id)
	rec = call(t, api, staff, http.MethodPut, petitionPath(tenant, past.Id), with(petitionBody("An old one"), map[string]any{
		"closes_at": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339),
	}))
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Petition](t, rec); got.Status != oapi.PetitionStatusClosed {
		t.Errorf("past its closing time = %s", got.Status)
	}
	requireError(t, call(t, api, owner, http.MethodPost, petitionPath(tenant, past.Id)+"/open", nil), http.StatusConflict, apierror.Conflict)
	draft := addPetition(t, api, staff, tenant, petitionBody("Still a draft"))
	for status, want := range map[string][]uuid.UUID{
		"":       {draft.Id, past.Id, p.Id},
		"open":   {p.Id},
		"closed": {past.Id},
		"draft":  {draft.Id},
	} {
		query := ""
		if status != "" {
			query = "?status=" + status
		}
		rec := call(t, api, staff, http.MethodGet, petitionsPath(tenant)+query, nil)
		requireStatus(t, rec, http.StatusOK)
		var got []uuid.UUID
		for _, x := range decode[oapi.PetitionPage](t, rec).Data {
			got = append(got, x.Id)
		}
		if !equalIDs(got, want) {
			t.Errorf("status %q: %v, want %v", status, got, want)
		}
	}
	requireStatus(t, call(t, api, staff, http.MethodGet, petitionsPath(tenant)+"?status=paused", nil), http.StatusBadRequest)
	// Paging.
	rec = call(t, api, staff, http.MethodGet, petitionsPath(tenant)+"?limit=2", nil)
	requireStatus(t, rec, http.StatusOK)
	first := decode[oapi.PetitionPage](t, rec)
	if len(first.Data) != 2 || first.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", first)
	}
	rec = call(t, api, staff, http.MethodGet, petitionsPath(tenant)+"?limit=2&cursor="+*first.Page.NextCursor, nil)
	requireStatus(t, rec, http.StatusOK)
	if second := decode[oapi.PetitionPage](t, rec); len(second.Data) != 1 || second.Data[0].Id != p.Id || second.Page.NextCursor != nil {
		t.Errorf("second page = %+v", second)
	}

	// Deleting is owners' and admins'; a deleted petition is gone.
	requireError(t, call(t, api, staff, http.MethodDelete, petitionPath(tenant, draft.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, petitionPath(tenant, draft.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, petitionPath(tenant, draft.Id), nil), http.StatusNotFound, apierror.NotFound)

	// Another workspace's petition is not there.
	other := newTeamOfKind(t, api, "Example Group", oapi.TenantKindAdvocacy)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, petitionPath(other.tenant.Id, p.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, petitionPath(tenant, p.Id), nil), http.StatusNotFound, apierror.NotFound)

	actions := strings.Join(auditActions(t, tenant, owner), "\n")
	for _, want := range []string{"petition.created", "petition.updated", "petition.opened", "petition.deleted"} {
		if !strings.Contains(actions, want) {
			t.Errorf("audit log has no %s:\n%s", want, actions)
		}
	}
}

func TestSigningAPetition(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeamOfKind(t, api, "Example Library Friends", oapi.TenantKindCharity)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	tag := addTag(t, api, admin, tenant, "Library")
	p := addPetition(t, api, staff, tenant, with(petitionBody("Keep the library open"), map[string]any{
		"title_fr": "Gardons la bibliothèque ouverte", "statement_fr": "Nous demandons au conseil de garder la bibliothèque ouverte.",
		"goal": 500, "ask_postal_code": true, "ask_comment": true, "tag_ids": []uuid.UUID{tag.Id},
	}))

	// A draft has no page.
	requireStatus(t, publicPetition(t, api, p.PublicKey), http.StatusNotFound)
	putMailSettings(t, api, admin, tenant)
	openPetition(t, api, admin, tenant, p.Id)

	rec := publicPetition(t, api, p.PublicKey)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PublicPetition](t, rec)
	if page.TitleFr == nil || *page.TitleFr != "Gardons la bibliothèque ouverte" || page.Signatures == nil || *page.Signatures != 0 ||
		page.Goal == nil || *page.Goal != 500 || !page.AskPostalCode || page.AddressedTo != "Example Town Council" ||
		page.Organisation.Name != "Example Office" {
		t.Errorf("page = %+v", page)
	}
	if strings.Contains(rec.Body.String(), p.Id.String()) {
		t.Errorf("the page shows the petition's id: %s", rec.Body.String())
	}
	for _, key := range []string{"", "nonsense", "abcdefghjkmn"} {
		requireStatus(t, publicPetition(t, api, key), http.StatusNotFound)
	}

	lea := map[string]any{
		"first_name": "Léa", "last_name": "Tremblay", "email": "lea.tremblay@example.test", "language": "fr",
		"postal_code": " k1a0b1 ", "comment": "Ma famille y va chaque samedi.",
	}
	for field, change := range map[string]map[string]any{
		"email":       {"email": "lea.tremblay"},
		"last_name":   {"last_name": " "},
		"postal_code": {"postal_code": " "},
		"language":    {"language": "de"},
		"comment":     {"comment": strings.Repeat("a", 501)},
	} {
		body := requireError(t, signPetition(t, api, p.PublicKey, with(lea, change)), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, body.Details)
		}
	}
	requireError(t, signPetition(t, api, p.PublicKey, with(lea, map[string]any{"postal_code": "K1A 0B1!"})), http.StatusUnprocessableEntity, apierror.ValidationFailed)

	// Signing sends a link; nothing counts and no one is added yet.
	requireStatus(t, signPetition(t, api, p.PublicKey, lea), http.StatusAccepted)
	mail := waitForMail(t, box, "lea.tremblay@example.test", 1)[0]
	m := petitionConfirmLink.FindStringSubmatch(mail.Text)
	if m == nil || m[1] != "fr" || mail.Subject != "Confirmez votre signature : Gardons la bibliothèque ouverte" || strings.Contains(mail.Text, "Léa") {
		t.Fatalf("message = %+v", mail)
	}
	token := m[2]
	if got := getPetition(t, api, staff, tenant, p.Id); got.Signatures != 0 || len(findPeople(t, api, staff, tenant, "Léa")) != 0 {
		t.Errorf("before confirming: %d signatures", got.Signatures)
	}
	// Signing again within a day, or as a program, sends nothing more.
	requireStatus(t, signPetition(t, api, p.PublicKey, with(lea, map[string]any{"email": "LEA.Tremblay@example.test"})), http.StatusAccepted)
	requireStatus(t, signPetition(t, api, p.PublicKey, with(lea, map[string]any{"email": "bot@example.test", "website": "https://spam.example.test"})), http.StatusAccepted)

	// Reading the link changes nothing; confirming adds Léa with the
	// petition's tag and no consent, as she did not tick the box.
	rec = confirmSignature(t, api, http.MethodGet, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.PetitionSignatureConfirmation](t, rec); c.Confirmed || c.Title != "Gardons la bibliothèque ouverte" || c.Language != "fr" {
		t.Errorf("confirmation = %+v", c)
	}
	rec = confirmSignature(t, api, http.MethodPost, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.PetitionSignatureConfirmation](t, rec); !c.Confirmed || c.AlreadySigned {
		t.Errorf("confirmation = %+v", c)
	}
	found := findPeople(t, api, staff, tenant, "Léa")
	if len(found) != 1 {
		t.Fatalf("%d people named Léa", len(found))
	}
	lp := getPerson(t, api, staff, tenant, found[0].Id)
	if lp.Language != "fr" || lp.Consent.Email == oapi.OptedIn || len(lp.Tags) != 1 || lp.Tags[0].Id != tag.Id {
		t.Errorf("léa = %+v", lp)
	}
	if history := consentHistory(t, api, staff, tenant, lp.Id, "50"); len(history) != 0 {
		t.Errorf("consent recorded without the box ticked: %+v", history)
	}
	sigs := petitionSignatures(t, api, staff, tenant, p.Id)
	if len(sigs) != 1 || sigs[0].Person.Id != lp.Id || sigs[0].PostalCode == nil || *sigs[0].PostalCode != "K1A 0B1" ||
		sigs[0].Comment == nil || sigs[0].Language != oapi.PetitionSignatureLanguageFr {
		t.Errorf("signatures = %+v", sigs)
	}
	requireStatus(t, confirmSignature(t, api, http.MethodPost, token), http.StatusOK)
	if got := getPetition(t, api, staff, tenant, p.Id); got.Signatures != 1 {
		t.Errorf("%d signatures after following the link twice", got.Signatures)
	}

	// Sam ticks the box: consent is recorded, on the person already
	// there with the address. Signing again later is not counted twice.
	existing := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Samuel", "emails": []string{"sam@example.test"}})
	sam := map[string]any{"first_name": "Sam", "last_name": "Example", "email": "sam@example.test", "language": "en", "postal_code": "H2X 1Y4",
		"keep_informed": true}
	requireStatus(t, signPetition(t, api, p.PublicKey, sam), http.StatusAccepted)
	sm := petitionConfirmLink.FindStringSubmatch(waitForMail(t, box, "sam@example.test", 1)[0].Text)
	requireStatus(t, confirmSignature(t, api, http.MethodPost, sm[2]), http.StatusOK)
	if got := findPeople(t, api, staff, tenant, "Sam"); len(got) != 0 {
		t.Errorf("a second Sam was added: %+v", got)
	}
	if history := consentHistory(t, api, staff, tenant, existing.Id, "50"); len(history) != 1 || history[0].Source != oapi.ConsentSourcePetition {
		t.Errorf("sam's consent = %+v", history)
	}
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE petition_signatures SET created_at = now() - interval '2 days' WHERE status = 'confirmed'"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, signPetition(t, api, p.PublicKey, sam), http.StatusAccepted)
	again := petitionConfirmLink.FindStringSubmatch(waitForMail(t, box, "sam@example.test", 2)[1].Text)
	rec = confirmSignature(t, api, http.MethodPost, again[2])
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.PetitionSignatureConfirmation](t, rec); !c.Confirmed || !c.AlreadySigned {
		t.Errorf("signing twice = %+v", c)
	}
	if got := getPetition(t, api, staff, tenant, p.Id); got.Signatures != 2 {
		t.Errorf("signatures = %d, want 2", got.Signatures)
	}

	// The signature is on the person's timeline.
	items := timelineOf(t, api, staff, tenant, existing.Id, url.Values{"show": {"petitions"}})
	if len(items) != 1 || items[0].Kind != oapi.TimelineItemKindPetitionSigned || items[0].Petition == nil || items[0].Petition.Id != p.Id {
		t.Errorf("timeline = %+v", items)
	}

	// A page that does not show the count shows none.
	rec = call(t, api, staff, http.MethodPut, petitionPath(tenant, p.Id), with(petitionBody("Keep the library open"), map[string]any{
		"title_fr": "Gardons la bibliothèque ouverte", "statement_fr": "Nous demandons au conseil de garder la bibliothèque ouverte.",
		"show_count": false, "ask_postal_code": true, "tag_ids": []uuid.UUID{tag.Id},
	}))
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.PublicPetition](t, publicPetition(t, api, p.PublicKey)); page.Signatures != nil {
		t.Errorf("the count is shown: %d", *page.Signatures)
	}
	// Once signed, what was signed cannot change.
	requireError(t, call(t, api, staff, http.MethodPut, petitionPath(tenant, p.Id), petitionBody("Something else")), http.StatusConflict, apierror.Conflict)

	// Removing a signature is owners' and admins'; it stops counting and
	// its postal code and comment go.
	requireError(t, call(t, api, staff, http.MethodDelete, petitionPath(tenant, p.Id)+"/signatures/"+sigs[0].Id.String(), nil),
		http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, petitionPath(tenant, p.Id)+"/signatures/"+sigs[0].Id.String(), nil), http.StatusNoContent)
	requireStatus(t, call(t, api, admin, http.MethodDelete, petitionPath(tenant, p.Id)+"/signatures/"+sigs[0].Id.String(), nil), http.StatusNotFound)
	if got := getPetition(t, api, staff, tenant, p.Id); got.Signatures != 1 {
		t.Errorf("after removing one: %d signatures", got.Signatures)
	}
	var postal *string
	if err := db.Superuser.QueryRow(t.Context(), "SELECT postal_code FROM petition_signatures WHERE id = $1", sigs[0].Id).Scan(&postal); err != nil || postal != nil {
		t.Errorf("a removed signature keeps its postal code: %v (%v)", postal, err)
	}

	// The signature sheet is owners' and admins', and recorded.
	requireError(t, call(t, api, staff, http.MethodPost, petitionPath(tenant, p.Id)+"/signature-sheet", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, owner, http.MethodPost, petitionPath(tenant, p.Id)+"/signature-sheet", nil), http.StatusNoContent)

	// Links that are not Writ's, that ran out, or whose petition closed,
	// find nothing.
	for _, bad := range []string{"", "nonsense", strings.Repeat("A", 43)} {
		requireStatus(t, confirmSignature(t, api, http.MethodGet, bad), http.StatusNotFound)
	}
	requireStatus(t, signPetition(t, api, p.PublicKey, map[string]any{"first_name": "Ola", "last_name": "Example", "email": "ola@example.test",
		"language": "en", "postal_code": "M5V 2T6"}), http.StatusAccepted)
	om := petitionConfirmLink.FindStringSubmatch(waitForMail(t, box, "ola@example.test", 1)[0].Text)
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE petition_signatures SET expires_at = now() - interval '1 minute' WHERE email = 'ola@example.test'"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, confirmSignature(t, api, http.MethodPost, om[2]), http.StatusNotFound)
	requireStatus(t, signPetition(t, api, p.PublicKey, map[string]any{"first_name": "Pat", "last_name": "Example", "email": "pat@example.test",
		"language": "en", "postal_code": "V6B 1A1"}), http.StatusAccepted)
	pm := petitionConfirmLink.FindStringSubmatch(waitForMail(t, box, "pat@example.test", 1)[0].Text)
	requireStatus(t, call(t, api, admin, http.MethodPost, petitionPath(tenant, p.Id)+"/close", nil), http.StatusOK)
	requireStatus(t, publicPetition(t, api, p.PublicKey), http.StatusNotFound)
	requireStatus(t, confirmSignature(t, api, http.MethodPost, pm[2]), http.StatusNotFound)
	if got := findPeople(t, api, staff, tenant, "Pat"); len(got) != 0 {
		t.Errorf("added by a link to a closed petition: %+v", got)
	}
	// A confirmed link still says so after closing.
	requireStatus(t, confirmSignature(t, api, http.MethodGet, token), http.StatusOK)

	actions := strings.Join(auditActions(t, tenant, owner), "\n")
	if strings.Count(actions, "petition_signature.confirmed") != 3 || !strings.Contains(actions, "petition_signature.removed") ||
		!strings.Contains(actions, "petition.sheet_opened") || !strings.Contains(actions, "petition.closed") || strings.Contains(actions, "lea.tremblay") {
		t.Errorf("audit log = %s", actions)
	}
}

func TestMergingMovesPetitions(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Group", oapi.TenantKindAdvocacy)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	both := addPetition(t, api, staff, tenant, petitionBody("Both signed"))
	only := addPetition(t, api, staff, tenant, petitionBody("The duplicate signed"))
	keep := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Again"})
	for _, s := range []struct{ petition, person uuid.UUID }{{both.Id, keep.Id}, {both.Id, dup.Id}, {only.Id, dup.Id}} {
		if _, err := db.Superuser.Exec(t.Context(), `INSERT INTO petition_signatures (tenant_id, petition_id, person_id, status, language, confirmed_at)
			VALUES ($1, $2, $3, 'confirmed', 'en', now())`, tenant, s.petition, s.person); err != nil {
			t.Fatal(err)
		}
	}

	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)

	// One signature each, both the kept person's.
	for _, p := range []oapi.Petition{both, only} {
		sigs := petitionSignatures(t, api, staff, tenant, p.Id)
		if len(sigs) != 1 || sigs[0].Person.Id != keep.Id {
			t.Errorf("%s: signatures = %+v", p.Id, sigs)
		}
		if got := getPetition(t, api, staff, tenant, p.Id); got.Signatures != 1 {
			t.Errorf("%s counts %d signatures", p.Id, got.Signatures)
		}
	}
}

func TestAPersonsPetitionSignatures(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeamOfKind(t, api, "Example Campaign", oapi.TenantKindCampaign)
	owner, staff, volunteer := tm.people["owner"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	counted := addPetition(t, api, staff, tenant, petitionBody("Counted"))
	twice := addPetition(t, api, staff, tenant, petitionBody("Signed twice"))
	gone := addPetition(t, api, staff, tenant, petitionBody("Deleted since"))
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	other := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin"})
	insert := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Superuser.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const row = `INSERT INTO petition_signatures (tenant_id, petition_id, person_id, status, language, postal_code, comment, keep_informed,
		confirmed_at, removed_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	day := func(d int) time.Time { return time.Date(2026, 12, d, 15, 0, 0, 0, time.UTC) }
	insert(row, tenant, counted.Id, alex.Id, "confirmed", "fr", "K1A 0B1", "Pour mes enfants.", true, day(1), nil)
	insert(row, tenant, twice.Id, alex.Id, "confirmed", "en", nil, nil, false, day(2), nil)
	insert(row, tenant, twice.Id, alex.Id, "duplicate", "en", nil, nil, false, day(3), nil)
	insert(row, tenant, gone.Id, alex.Id, "removed", "en", nil, nil, false, day(4), day(5))
	insert(row, tenant, counted.Id, other.Id, "confirmed", "en", "H2X 1Y4", nil, false, day(6), nil)
	// A signature waiting for its link is linked to no one.
	insert(`INSERT INTO petition_signatures (tenant_id, petition_id, status, language, first_name, last_name, email, expires_at)
		VALUES ($1, $2, 'pending', 'en', 'Alex', 'Example', 'alex@example.test', now() + interval '7 days')`, tenant, counted.Id)
	requireStatus(t, call(t, api, owner, http.MethodDelete, petitionPath(tenant, gone.Id), nil), http.StatusNoContent)

	path := personPath(tenant, alex.Id) + "/petition-signatures"
	rec := call(t, api, staff, http.MethodGet, path, nil)
	requireStatus(t, rec, http.StatusOK)
	got := decode[oapi.PersonPetitionSignaturePage](t, rec).Data
	if len(got) != 4 {
		t.Fatalf("%d signatures, want 4: %+v", len(got), got)
	}
	// Newest first: removed, duplicate, confirmed, then the one with what Alex gave.
	removed, dup, first, oldest := got[0], got[1], got[2], got[3]
	if removed.Status != oapi.PersonPetitionSignatureStatusRemoved || !removed.Petition.Deleted || removed.Petition.Id != gone.Id ||
		removed.RemovedAt == nil || !removed.RemovedAt.Equal(day(5)) || removed.PostalCode != nil {
		t.Errorf("removed = %+v", removed)
	}
	if dup.Status != oapi.PersonPetitionSignatureStatusDuplicate || dup.Petition.Id != twice.Id || first.Status != oapi.PersonPetitionSignatureStatusConfirmed {
		t.Errorf("signed twice = %+v, %+v", dup, first)
	}
	if oldest.Petition.Id != counted.Id || oldest.Petition.TitleEn == nil || *oldest.Petition.TitleEn != "Counted" || oldest.Petition.Deleted ||
		oldest.PostalCode == nil || *oldest.PostalCode != "K1A 0B1" || oldest.Comment == nil || !oldest.KeepInformed ||
		oldest.Language != oapi.PersonPetitionSignatureLanguageFr || !oldest.SignedAt.Equal(day(1)) {
		t.Errorf("oldest = %+v", oldest)
	}

	// One at a time, by cursor; a cursor from someone else's list is refused.
	rec = call(t, api, staff, http.MethodGet, path+"?limit=3", nil)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PersonPetitionSignaturePage](t, rec)
	if len(page.Data) != 3 || page.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	rec = call(t, api, staff, http.MethodGet, path+"?limit=3&cursor="+url.QueryEscape(*page.Page.NextCursor), nil)
	requireStatus(t, rec, http.StatusOK)
	if rest := decode[oapi.PersonPetitionSignaturePage](t, rec); len(rest.Data) != 1 || rest.Data[0].Id != oldest.Id || rest.Page.NextCursor != nil {
		t.Errorf("second page = %+v", rest)
	}
	rec = call(t, api, staff, http.MethodGet, personPath(tenant, other.Id)+"/petition-signatures?limit=3&cursor="+url.QueryEscape(*page.Page.NextCursor), nil)
	requireError(t, rec, http.StatusBadRequest, apierror.InvalidCursor)

	// Volunteers see none; another workspace's person has none here; a
	// workspace without the pack has no such list.
	requireError(t, call(t, api, volunteer, http.MethodGet, path, nil), http.StatusForbidden, apierror.PermissionDenied)
	elsewhere := newTeamOfKind(t, api, "Example Advocates", oapi.TenantKindAdvocacy)
	rec = call(t, api, elsewhere.people["staff"], http.MethodGet, personPath(elsewhere.tenant.Id, alex.Id)+"/petition-signatures", nil)
	requireStatus(t, rec, http.StatusOK)
	if n := len(decode[oapi.PersonPetitionSignaturePage](t, rec).Data); n != 0 {
		t.Errorf("another workspace sees %d of Alex's signatures", n)
	}
	office := newTeamOfKind(t, api, "Example Office", oapi.TenantKindOffice)
	requireStatus(t, call(t, api, office.people["staff"], http.MethodGet, personPath(office.tenant.Id, alex.Id)+"/petition-signatures", nil), http.StatusNotFound)
}

func slicesContain[T comparable](s []T, v T) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func equalIDs(a, b []uuid.UUID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
