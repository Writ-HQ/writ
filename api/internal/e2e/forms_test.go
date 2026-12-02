package e2e

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// Everyone here is fictional.

func signupFormsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/signup-forms"
}

func signupFormPath(tenantID, formID uuid.UUID) string {
	return signupFormsPath(tenantID) + "/" + formID.String()
}

var newsletter = map[string]any{
	"name": "Newsletter",
	"en":   map[string]any{"title": "Get our newsletter", "intro": "Once a month, about the riding."},
	"fr":   map[string]any{"title": "Recevez notre bulletin"},
}

func with(base map[string]any, changes map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range changes {
		out[k] = v
	}
	return out
}

func createSignupForm(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.SignupForm {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, signupFormsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.SignupForm](t, rec)
}

func getSignupForm(t *testing.T, api http.Handler, as person, tenantID, formID uuid.UUID) oapi.SignupForm {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, signupFormPath(tenantID, formID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.SignupForm](t, rec)
}

// The public operations, called with no token, as a visitor's browser
// does.
func publicForm(t *testing.T, api http.Handler, key string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodGet, "/v1/signup-form?"+url.Values{"key": {key}}.Encode(), nil)
}

func signUp(t *testing.T, api http.Handler, key string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodPost, "/v1/signup?"+url.Values{"key": {key}}.Encode(), body)
}

func confirmSignup(t *testing.T, api http.Handler, method, token string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, method, "/v1/signup/confirm?"+url.Values{"token": {token}}.Encode(), nil)
}

var confirmLink = regexp.MustCompile(`https://app\.example\.test/(en|fr)/forms/confirm\?token=([A-Za-z0-9_-]+)`)

// waitForMail waits until n messages have gone to an address.
func waitForMail(t *testing.T, box *outbox, address string, n int) []messaging.Email {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if got := box.to(address); len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d messages to %s, want %d", len(box.to(address)), address, n)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// linkIn returns the confirmation link's language and token.
func linkIn(t *testing.T, e messaging.Email) (string, string) {
	t.Helper()
	m := confirmLink.FindStringSubmatch(e.Text)
	if m == nil || !strings.Contains(e.HTML, m[0]) {
		t.Fatalf("no confirmation link in %q", e.Text)
	}
	return m[1], m[2]
}

// findPeople returns the tenant's people with this first name.
func findPeople(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, firstName string) []oapi.Person {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, peoplePath(tenantID)+"?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	var out []oapi.Person
	for _, p := range decode[oapi.PersonList](t, rec).Data {
		if p.FirstName == firstName {
			out = append(out, p)
		}
	}
	return out
}

func tagNames(p oapi.Person) []string {
	var out []string
	for _, tag := range p.Tags {
		out = append(out, tag.Name)
	}
	return out
}

func TestSignupForms(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff, volunteer := tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Volunteers have nothing to do with forms; staff read them; owners
	// and admins make and change them.
	requireError(t, call(t, api, volunteer, http.MethodGet, signupFormsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, staff, http.MethodPost, signupFormsPath(tenant), newsletter), http.StatusForbidden, apierror.PermissionDenied)

	// An open form says who is asking, so it needs the mail settings; a
	// closed one does not.
	requireError(t, call(t, api, admin, http.MethodPost, signupFormsPath(tenant), newsletter), http.StatusConflict, apierror.MailSettingsRequired)
	closed := createSignupForm(t, api, admin, tenant, with(newsletter, map[string]any{"name": "Events", "status": "closed"}))
	if closed.Status != oapi.SignupFormStatusClosed || len(closed.Key) != 12 || closed.TagIds == nil || len(closed.TagIds) != 0 ||
		closed.CreatedBy != admin.id || closed.Stats.Pending != 0 || closed.En.Intro == nil || closed.Fr.Intro != nil {
		t.Errorf("closed form = %+v", closed)
	}
	requireError(t, call(t, api, admin, http.MethodPatch, signupFormPath(tenant, closed.Id), map[string]any{"status": "open"}),
		http.StatusConflict, apierror.MailSettingsRequired)
	putMailSettings(t, api, admin, tenant)

	tag := addTag(t, api, admin, tenant, "Newsletter")
	form := createSignupForm(t, api, admin, tenant, with(newsletter, map[string]any{"tag_ids": []uuid.UUID{tag.Id, tag.Id}}))
	if form.Status != oapi.SignupFormStatusOpen || !slices.Equal(form.TagIds, []uuid.UUID{tag.Id}) || form.AskPhone || form.Key == closed.Key {
		t.Errorf("form = %+v", form)
	}
	for _, body := range []map[string]any{
		with(newsletter, map[string]any{"name": " "}),
		with(newsletter, map[string]any{"en": map[string]any{"title": ""}}),
		with(newsletter, map[string]any{"fr": map[string]any{"title": "Deux\nlignes"}}),
		with(newsletter, map[string]any{"status": "paused"}),
		with(newsletter, map[string]any{"tag_ids": []uuid.UUID{uuid.New()}}),
	} {
		requireError(t, call(t, api, admin, http.MethodPost, signupFormsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}

	// Changing a form changes only what is sent.
	rec := call(t, api, admin, http.MethodPatch, signupFormPath(tenant, closed.Id), map[string]any{"status": "open", "ask_phone": true})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.SignupForm](t, rec); got.Status != oapi.SignupFormStatusOpen || !got.AskPhone || got.Name != "Events" ||
		got.Key != closed.Key || got.En.Title != "Get our newsletter" {
		t.Errorf("changed form = %+v", got)
	}
	requireError(t, call(t, api, admin, http.MethodPatch, signupFormPath(tenant, closed.Id), map[string]any{"name": ""}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, staff, http.MethodPatch, signupFormPath(tenant, closed.Id), map[string]any{"name": "Mine"}),
		http.StatusForbidden, apierror.PermissionDenied)

	// Staff list them, newest first, one page at a time.
	rec = call(t, api, staff, http.MethodGet, signupFormsPath(tenant)+"?limit=1", nil)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.SignupFormPage](t, rec)
	if len(page.Data) != 1 || page.Data[0].Id != form.Id || page.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	rec = call(t, api, staff, http.MethodGet, signupFormsPath(tenant)+"?"+url.Values{"limit": {"1"}, "cursor": {*page.Page.NextCursor}}.Encode(), nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.SignupFormPage](t, rec); len(page.Data) != 1 || page.Data[0].Id != closed.Id || page.Page.NextCursor != nil {
		t.Errorf("second page = %+v", page)
	}
	requireError(t, call(t, api, staff, http.MethodGet, signupFormsPath(tenant)+"?cursor=nonsense", nil), http.StatusBadRequest, apierror.InvalidCursor)
	if got := getSignupForm(t, api, staff, tenant, form.Id); got.Name != "Newsletter" {
		t.Errorf("form = %+v", got)
	}

	// Deleting one takes its page down.
	requireStatus(t, publicForm(t, api, closed.Key), http.StatusOK)
	requireError(t, call(t, api, staff, http.MethodDelete, signupFormPath(tenant, closed.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, signupFormPath(tenant, closed.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, signupFormPath(tenant, closed.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, admin, http.MethodDelete, signupFormPath(tenant, closed.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, publicForm(t, api, closed.Key), http.StatusNotFound, apierror.NotFound)

	var actions []string
	for _, entry := range auditActions(t, tenant, admin) {
		if strings.HasPrefix(entry, "signup_form.") {
			actions = append(actions, strings.Fields(entry)[0])
		}
	}
	if want := []string{"signup_form.created", "signup_form.created", "signup_form.updated", "signup_form.deleted"}; !slices.Equal(actions, want) {
		t.Errorf("audit = %v, want %v", actions, want)
	}
}

func TestSigningUpThroughAForm(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	tag := addTag(t, api, admin, tenant, "Newsletter")
	form := createSignupForm(t, api, admin, tenant, with(newsletter, map[string]any{"tag_ids": []uuid.UUID{tag.Id}, "ask_phone": true}))

	// The page: the form in both languages, and who is asking.
	rec := publicForm(t, api, form.Key)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PublicSignupForm](t, rec)
	if page.Key != form.Key || page.En.Title != "Get our newsletter" || page.Fr.Title != "Recevez notre bulletin" || !page.AskPhone ||
		page.Organisation.Name != "Example Office" || page.Organisation.Email != "office@example.test" ||
		page.Organisation.PostalAddress != "1 Example St\nOttawa ON  K1A 0A1" {
		t.Errorf("page = %+v", page)
	}
	if strings.Contains(rec.Body.String(), "Newsletter") || strings.Contains(rec.Body.String(), form.Id.String()) {
		t.Errorf("the page shows the team's own name or id for the form: %s", rec.Body.String())
	}
	for _, key := range []string{"", "nonsense", "abcdefghjkmn"} {
		requireError(t, publicForm(t, api, key), http.StatusNotFound, apierror.NotFound)
	}

	lea := map[string]any{
		"first_name": "Léa", "last_name": "Tremblay", "email": "lea.tremblay@example.test", "phone": "613 555 0142",
		"language": "fr", "consent": true,
	}
	// What is wrong is said, whatever the form.
	for field, change := range map[string]map[string]any{
		"consent":    {"consent": false},
		"email":      {"email": "lea.tremblay"},
		"phone":      {"phone": "12"},
		"first_name": {"first_name": " "},
		"language":   {"language": "de"},
	} {
		body := requireError(t, signUp(t, api, form.Key, with(lea, change)), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || len(*body.Details) != 1 || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, body.Details)
		}
	}
	requireError(t, signUp(t, api, "abcdefghjkmn", lea), http.StatusNotFound, apierror.NotFound)

	// Asking sends a link, and adds no one yet.
	requireStatus(t, signUp(t, api, form.Key, lea), http.StatusAccepted)
	mail := waitForMail(t, box, "lea.tremblay@example.test", 1)[0]
	lang, token := linkIn(t, mail)
	if lang != "fr" || mail.Subject != "Confirmez votre abonnement : Example Office" || mail.FromName != "Example Office" ||
		mail.ReplyTo != "office@example.test" || mail.Unsubscribe != "" ||
		!strings.Contains(mail.Text, "« Recevez notre bulletin »") || !strings.Contains(mail.Text, "1 Example St") {
		t.Errorf("message = %+v", mail)
	}
	// Nothing the person typed is in it: a form cannot send a stranger
	// words of someone else's choosing.
	if strings.Contains(mail.Text, "Léa") || strings.Contains(mail.Text, "Tremblay") || strings.Contains(mail.HTML, "Léa") {
		t.Errorf("the message repeats what was typed: %s", mail.Text)
	}
	if mail.Tags["tenant"] != tenant.String() || mail.Tags["signup"] == "" {
		t.Errorf("tags = %v", mail.Tags)
	}
	if got := findPeople(t, api, staff, tenant, "Léa"); len(got) != 0 {
		t.Errorf("added before confirming: %+v", got)
	}

	// Asking again within a day sends nothing more; a program filling in
	// the hidden field is told the same as anyone and nothing happens.
	requireStatus(t, signUp(t, api, form.Key, with(lea, map[string]any{"email": "LEA.Tremblay@example.test"})), http.StatusAccepted)
	requireStatus(t, signUp(t, api, form.Key, with(lea, map[string]any{"email": "bot@example.test", "website": "https://spam.example.test"})),
		http.StatusAccepted)
	if got := getSignupForm(t, api, staff, tenant, form.Id); got.Stats.Pending != 1 || got.Stats.Confirmed != 0 {
		t.Errorf("stats = %+v", got.Stats)
	}

	// Reading the link changes nothing: mail scanners open links.
	rec = confirmSignup(t, api, http.MethodGet, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.SignupConfirmation](t, rec); c.Confirmed || c.Language != oapi.SignupConfirmationLanguageFr ||
		c.OrganisationName != "Example Office" || c.Title != "Recevez notre bulletin" {
		t.Errorf("confirmation = %+v", c)
	}
	if got := findPeople(t, api, staff, tenant, "Léa"); len(got) != 0 {
		t.Errorf("added by reading the link: %+v", got)
	}

	// Confirming adds her, opted in, with the form's tag.
	rec = confirmSignup(t, api, http.MethodPost, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.SignupConfirmation](t, rec); !c.Confirmed {
		t.Errorf("confirmation = %+v", c)
	}
	found := findPeople(t, api, staff, tenant, "Léa")
	if len(found) != 1 {
		t.Fatalf("%d people named Léa", len(found))
	}
	p := getPerson(t, api, staff, tenant, found[0].Id)
	if p.LastName != "Tremblay" || p.Language != "fr" || !slices.Equal(p.Emails, []string{"lea.tremblay@example.test"}) ||
		len(p.Phones) != 1 || p.Phones[0].Number != "+16135550142" || p.Consent.Email != oapi.OptedIn ||
		!slices.Equal(tagNames(p), []string{"Newsletter"}) {
		t.Errorf("person = %+v", p)
	}
	history := consentHistory(t, api, staff, tenant, p.Id, "50")
	if len(history) != 1 || history[0].Source != oapi.ConsentSourceSignupForm || history[0].RecordedBy != nil ||
		history[0].Note == nil || *history[0].Note != "Signup form: Newsletter" {
		t.Errorf("consent history = %+v", history)
	}

	// Following the link again changes nothing.
	rec = confirmSignup(t, api, http.MethodPost, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.SignupConfirmation](t, rec); !c.Confirmed {
		t.Errorf("second confirmation = %+v", c)
	}
	if got := findPeople(t, api, staff, tenant, "Léa"); len(got) != 1 {
		t.Errorf("%d people named Léa after following the link twice", len(got))
	}
	if got := consentHistory(t, api, staff, tenant, p.Id, "50"); len(got) != 1 {
		t.Errorf("consent recorded %d times", len(got))
	}
	if got := getSignupForm(t, api, staff, tenant, form.Id); got.Stats.Pending != 0 || got.Stats.Confirmed != 1 {
		t.Errorf("stats = %+v", got.Stats)
	}
	var confirmed []string
	for _, entry := range auditActions(t, tenant, admin) {
		if strings.HasPrefix(entry, "signup.confirmed") {
			confirmed = append(confirmed, entry)
		}
	}
	if len(confirmed) != 1 || !strings.Contains(confirmed[0], `"added": true`) || !strings.Contains(confirmed[0], "by "+uuid.Nil.String()) {
		t.Errorf("audit = %v", confirmed)
	}

	// Someone the team already knows keeps everything they have; the
	// form only records their consent and adds the tag.
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "last_name": "Okafor", "language": "en",
		"emails": []string{"sam.okafor@example.test"}})
	recordConsent(t, api, staff, tenant, sam.Id, map[string]any{"channel": "email", "status": "opted_out", "source": "phone_call"})
	requireStatus(t, signUp(t, api, form.Key, map[string]any{
		"first_name": "Samuel", "last_name": "O.", "email": "Sam.Okafor@example.test", "language": "fr", "consent": true,
	}), http.StatusAccepted)
	_, token = linkIn(t, waitForMail(t, box, "Sam.Okafor@example.test", 1)[0])
	requireStatus(t, confirmSignup(t, api, http.MethodPost, token), http.StatusOK)
	p = getPerson(t, api, staff, tenant, sam.Id)
	if p.FirstName != "Sam" || p.LastName != "Okafor" || p.Language != "en" || !slices.Equal(p.Emails, []string{"sam.okafor@example.test"}) ||
		p.Consent.Email != oapi.OptedIn || !slices.Equal(tagNames(p), []string{"Newsletter"}) {
		t.Errorf("Sam = %+v", p)
	}
	if got := findPeople(t, api, staff, tenant, "Samuel"); len(got) != 0 {
		t.Errorf("a second Sam was added: %+v", got)
	}

	// A link that was never made, or has expired, finds nothing.
	for _, bad := range []string{"", "nonsense", strings.Repeat("A", 43)} {
		requireError(t, confirmSignup(t, api, http.MethodGet, bad), http.StatusNotFound, apierror.NotFound)
		requireError(t, confirmSignup(t, api, http.MethodPost, bad), http.StatusNotFound, apierror.NotFound)
	}
	requireStatus(t, signUp(t, api, form.Key, with(lea, map[string]any{"first_name": "Jo", "email": "jo@example.test"})), http.StatusAccepted)
	_, late := linkIn(t, waitForMail(t, box, "jo@example.test", 1)[0])
	if _, err := db.Superuser.Exec(t.Context(),
		"UPDATE signup_submissions SET expires_at = now() - interval '1 minute' WHERE tenant_id = $1 AND status = 'pending'", tenant); err != nil {
		t.Fatal(err)
	}
	requireError(t, confirmSignup(t, api, http.MethodPost, late), http.StatusNotFound, apierror.NotFound)
	if got := findPeople(t, api, staff, tenant, "Jo"); len(got) != 0 {
		t.Errorf("added through an expired link: %+v", got)
	}

	// A link sent before the form closed still works; the closed form
	// takes no one new.
	requireStatus(t, signUp(t, api, form.Key, with(lea, map[string]any{"first_name": "Ari", "email": "ari@example.test", "language": "en"})),
		http.StatusAccepted)
	lang, token = linkIn(t, waitForMail(t, box, "ari@example.test", 1)[0])
	if lang != "en" {
		t.Errorf("link language = %s", lang)
	}
	requireStatus(t, call(t, api, admin, http.MethodPatch, signupFormPath(tenant, form.Id), map[string]any{"status": "closed"}), http.StatusOK)
	requireError(t, publicForm(t, api, form.Key), http.StatusNotFound, apierror.NotFound)
	requireError(t, signUp(t, api, form.Key, with(lea, map[string]any{"email": "kim@example.test"})), http.StatusNotFound, apierror.NotFound)
	rec = confirmSignup(t, api, http.MethodPost, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.SignupConfirmation](t, rec); !c.Confirmed || c.Title != "Get our newsletter" {
		t.Errorf("confirmation = %+v", c)
	}
	if got := findPeople(t, api, staff, tenant, "Ari"); len(got) != 1 {
		t.Errorf("%d people named Ari", len(got))
	}
	if n := len(box.to("kim@example.test")) + len(box.to("bot@example.test")); n != 0 {
		t.Errorf("%d messages to addresses that should get none", n)
	}
}

func TestSignupFormsAreThisTenantsOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	form := createSignupForm(t, api, admin, tenant, newsletter)

	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	putMailSettings(t, api, outsider, other.Id)
	requireError(t, call(t, api, outsider, http.MethodGet, signupFormsPath(tenant), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodGet, signupFormPath(tenant, form.Id), nil), http.StatusNotFound, apierror.NotFound)
	for _, tc := range []struct {
		method string
		body   any
	}{
		{http.MethodGet, nil},
		{http.MethodPatch, map[string]any{"name": "Taken", "status": "closed"}},
		{http.MethodDelete, nil},
	} {
		requireError(t, call(t, api, outsider, tc.method, signupFormPath(other.Id, form.Id), tc.body), http.StatusNotFound, apierror.NotFound)
	}
	rec := call(t, api, outsider, http.MethodGet, signupFormsPath(other.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.SignupFormPage](t, rec); len(page.Data) != 0 {
		t.Errorf("the other tenant sees %+v", page.Data)
	}
	// A form of the other tenant's cannot give this tenant's tags.
	tag := addTag(t, api, admin, tenant, "Volunteers")
	requireError(t, call(t, api, outsider, http.MethodPost, signupFormsPath(other.Id), with(newsletter, map[string]any{"tag_ids": []uuid.UUID{tag.Id}})),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)

	if got := getSignupForm(t, api, staff, tenant, form.Id); got.Name != "Newsletter" || got.Status != oapi.SignupFormStatusOpen {
		t.Errorf("form = %+v", got)
	}
	requireStatus(t, publicForm(t, api, form.Key), http.StatusOK)
}
