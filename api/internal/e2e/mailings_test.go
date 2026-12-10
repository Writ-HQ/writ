package e2e

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/contacts"
	"github.com/Writ-HQ/writ/api/internal/database"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// outbox is a mail provider that keeps what it is given. After failAfter
// messages (when above zero) it fails as a provider that is down does.
type outbox struct {
	mu        sync.Mutex
	sent      []messaging.Email
	failAfter int
}

func (o *outbox) Send(_ context.Context, e messaging.Email) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.failAfter > 0 && len(o.sent) >= o.failAfter {
		return "", errors.New("the provider is down")
	}
	if _, err := e.Bytes(time.Now()); err != nil {
		return "", err
	}
	o.sent = append(o.sent, e)
	return "provider-" + uuid.NewString(), nil
}

func (o *outbox) mailer() messaging.Mailer {
	return messaging.Mailer{Sender: o, From: "mail@example.test", APIURL: "https://api.example.test", WebURL: "https://app.example.test"}
}

// to returns the messages sent to an address.
func (o *outbox) to(address string) []messaging.Email {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []messaging.Email
	for _, e := range o.sent {
		if e.To == address {
			out = append(out, e)
		}
	}
	return out
}

func (o *outbox) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.sent)
}

// only returns the one message sent to an address.
func (o *outbox) only(t *testing.T, address string) messaging.Email {
	t.Helper()
	got := o.to(address)
	if len(got) != 1 {
		t.Fatalf("%d messages to %s, want 1", len(got), address)
	}
	return got[0]
}

func tokenOf(t *testing.T, e messaging.Email) string {
	t.Helper()
	u, err := url.Parse(e.Unsubscribe)
	if err != nil || u.Query().Get("token") == "" {
		t.Fatalf("no token in %q", e.Unsubscribe)
	}
	return u.Query().Get("token")
}

func mailSettingsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/mail-settings"
}

func mailingsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/mailings"
}

func mailingPath(tenantID, mailingID uuid.UUID) string {
	return mailingsPath(tenantID) + "/" + mailingID.String()
}

var officeSettings = map[string]any{
	"from_name": "Example Office", "reply_to": "office@example.test", "postal_address": "1 Example St\nOttawa ON  K1A 0A1",
}

var townHall = map[string]any{
	"name": "Town hall",
	"en":   map[string]any{"subject": "Town hall", "body": "Join us on Monday."},
	"fr":   map[string]any{"subject": "Assemblée publique", "body": "Joignez-vous à nous lundi."},
}

func putMailSettings(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) {
	t.Helper()
	requireStatus(t, call(t, api, as, http.MethodPut, mailSettingsPath(tenantID), officeSettings), http.StatusOK)
}

func createMailing(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Mailing {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, mailingsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Mailing](t, rec)
}

func sendMailing(t *testing.T, api http.Handler, as person, tenantID, mailingID uuid.UUID) oapi.Mailing {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, mailingPath(tenantID, mailingID)+"/send", nil)
	requireStatus(t, rec, http.StatusAccepted)
	return decode[oapi.Mailing](t, rec)
}

func getMailing(t *testing.T, api http.Handler, as person, tenantID, mailingID uuid.UUID) oapi.Mailing {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, mailingPath(tenantID, mailingID), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Mailing](t, rec)
}

// waitForMailing reads a mailing until it has stopped sending.
func waitForMailing(t *testing.T, api http.Handler, as person, tenantID, mailingID uuid.UUID) oapi.Mailing {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		m := getMailing(t, api, as, tenantID, mailingID)
		if m.Status != oapi.MailingStatusSending {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("the mailing is still sending: %+v", m.Stats)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// unsubscribe calls the public unsubscribe endpoint, with no token of the
// API's own.
func unsubscribe(t *testing.T, api http.Handler, method, token string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, method, "/v1/unsubscribe?"+url.Values{"token": {token}}.Encode(), nil)
}

func TestMailings(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	optIn := func(id uuid.UUID) {
		recordConsent(t, api, staff, tenant, id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
	}
	elise := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Élise", "language": "fr", "emails": []string{"elise@example.test"}})
	optIn(elise.Id)
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "language": "en", "emails": []string{"sam@example.test", "s.okafor@example.test"}})
	optIn(sam.Id)
	jo := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo", "emails": []string{"jo@example.test"}})
	optIn(jo.Id)
	ari := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Ari", "language": "en", "emails": []string{"ari@example.test"}})
	optIn(ari.Id)
	// Never asked, so not sent a mailing that needs consent.
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Kim", "emails": []string{"kim@example.test"}})
	// Opted out.
	lee := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Lee", "emails": []string{"lee@example.test"}})
	recordConsent(t, api, staff, tenant, lee.Id, map[string]any{"channel": "email", "status": "opted_out", "source": "phone_call"})
	// No address.
	pat := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Pat"})
	optIn(pat.Id)
	// Deleted.
	gone := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Gone", "emails": []string{"gone@example.test"}})
	optIn(gone.Id)
	requireStatus(t, call(t, api, staff, http.MethodDelete, personPath(tenant, gone.Id), nil), http.StatusNoContent)

	// Mailings read people lightly (contacts.EachEmailable); it must say
	// what the whole person says, for the same people in the same order.
	requireEmailableMatchesPeople(t, tenant, staff)

	// Volunteers have nothing to do with mailings.
	for _, path := range []string{mailSettingsPath(tenant), mailingsPath(tenant)} {
		requireError(t, call(t, api, volunteer, http.MethodGet, path, nil), http.StatusForbidden, apierror.PermissionDenied)
	}
	requireError(t, call(t, api, volunteer, http.MethodPost, mailingsPath(tenant), townHall), http.StatusForbidden, apierror.PermissionDenied)

	// Settings: staff read them; owners and admins set them.
	rec := call(t, api, staff, http.MethodGet, mailSettingsPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if s := decode[oapi.MailSettings](t, rec); s.Configured || s.FromName != nil || s.ClicksCounted {
		t.Errorf("settings before = %+v", s)
	}
	requireError(t, call(t, api, staff, http.MethodPut, mailSettingsPath(tenant), officeSettings), http.StatusForbidden, apierror.PermissionDenied)
	for field, value := range map[string]string{"reply_to": "Office <office@example.test>", "from_name": "", "postal_address": " \n "} {
		body := map[string]any{}
		for k, v := range officeSettings {
			body[k] = v
		}
		body[field] = value
		requireError(t, call(t, api, admin, http.MethodPut, mailSettingsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}

	// Staff write drafts.
	draft := createMailing(t, api, staff, tenant, townHall)
	if draft.Status != oapi.MailingStatusDraft || !draft.RequireOptIn || draft.CreatedBy != staff.id || draft.ListId != nil ||
		draft.En == nil || draft.Fr == nil || draft.Fr.Subject != "Assemblée publique" || draft.RecipientCount != nil {
		t.Errorf("draft = %+v", draft)
	}
	for _, body := range []map[string]any{
		{"name": ""},
		{"name": "x", "en": map[string]any{"subject": "Line\nbreak", "body": "b"}},
		{"name": "x", "fr": map[string]any{"subject": "s", "body": "  "}},
		{"name": "x", "list_id": uuid.New()},
	} {
		requireError(t, call(t, api, staff, http.MethodPost, mailingsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	}

	// Before sending, staff can see who it would go to, by the rules
	// sending uses: the four who opted in and have an address. Élise in
	// French, Sam and Ari in English, Jo (language unknown) in both.
	rec = call(t, api, staff, http.MethodGet, mailingPath(tenant, draft.Id)+"/audience", nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.MailingAudience](t, rec); a.Count != 4 || a.En != 2 || a.Fr != 1 || a.Both != 1 {
		t.Errorf("audience = %+v, want 4: 2 en, 1 fr, 1 both", a)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, mailingPath(tenant, draft.Id)+"/audience", nil), http.StatusForbidden, apierror.PermissionDenied)

	// Only owners and admins send, and only once the settings are set.
	requireError(t, call(t, api, staff, http.MethodPost, mailingPath(tenant, draft.Id)+"/send", nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, admin, http.MethodPost, mailingPath(tenant, draft.Id)+"/send", nil), http.StatusConflict, apierror.MailSettingsRequired)
	putMailSettings(t, api, admin, tenant)
	rec = call(t, api, staff, http.MethodGet, mailSettingsPath(tenant), nil)
	if s := decode[oapi.MailSettings](t, rec); !s.Configured || s.ClicksCounted || *s.FromName != "Example Office" || *s.PostalAddress != "1 Example St\nOttawa ON  K1A 0A1" {
		t.Errorf("settings after = %+v", s)
	}

	sending := sendMailing(t, api, admin, tenant, draft.Id)
	if sending.Status != oapi.MailingStatusSending || sending.RecipientCount == nil || *sending.RecipientCount != 4 ||
		sending.SentBy == nil || *sending.SentBy != admin.id || sending.StartedAt == nil {
		t.Errorf("sending = %+v", sending)
	}
	sent := waitForMailing(t, api, staff, tenant, draft.Id)
	if sent.Status != oapi.MailingStatusSent || sent.FinishedAt == nil || sent.Stats == nil || sent.Stats.Sent != 4 || sent.Stats.Waiting != 0 || sent.Stats.Failed != 0 {
		t.Fatalf("sent = %+v, stats %+v", sent, sent.Stats)
	}

	// Each person got one message, in their language, from the office by
	// name, at their first address.
	if box.count() != 4 {
		t.Errorf("%d messages sent, want 4", box.count())
	}
	for _, address := range []string{"kim@example.test", "lee@example.test", "gone@example.test", "s.okafor@example.test"} {
		if n := len(box.to(address)); n != 0 {
			t.Errorf("%d messages to %s", n, address)
		}
	}
	toElise := box.only(t, "elise@example.test")
	if toElise.Subject != "Assemblée publique" || !strings.Contains(toElise.Text, "Pour ne plus recevoir de courriels de Example Office") ||
		toElise.From != "mail@example.test" || toElise.FromName != "Example Office" || toElise.ReplyTo != "office@example.test" ||
		!strings.HasPrefix(toElise.Unsubscribe, "https://api.example.test/v1/unsubscribe?token=") ||
		!strings.Contains(toElise.Text, "https://app.example.test/fr/unsubscribe?token="+tokenOf(t, toElise)) {
		t.Errorf("to Élise = %+v", toElise)
	}
	if got := box.only(t, "sam@example.test").Subject; got != "Town hall" {
		t.Errorf("to Sam = %q", got)
	}
	toJo := box.only(t, "jo@example.test")
	if toJo.Subject != "Town hall / Assemblée publique" || toJo.Tags["tenant"] != tenant.String() || toJo.Tags["mailing"] != draft.Id.String() {
		t.Errorf("to Jo = %+v", toJo)
	}
	toAri := box.only(t, "ari@example.test")
	tokens := map[string]bool{}
	for _, e := range box.to("elise@example.test") {
		tokens[tokenOf(t, e)] = true
	}
	for _, e := range []messaging.Email{toJo, toAri} {
		if tokens[tokenOf(t, e)] {
			t.Error("two people have the same unsubscribe token")
		}
	}

	// A sent mailing does not change, and stays.
	requireError(t, call(t, api, admin, http.MethodPost, mailingPath(tenant, draft.Id)+"/send", nil), http.StatusConflict, apierror.Conflict)
	// Nor is its audience counted again: recipient_count says who it went to.
	requireError(t, call(t, api, staff, http.MethodGet, mailingPath(tenant, draft.Id)+"/audience", nil), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodPatch, mailingPath(tenant, draft.Id), map[string]any{"name": "Changed"}), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodDelete, mailingPath(tenant, draft.Id), nil), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, admin, http.MethodPost, mailingPath(tenant, draft.Id)+"/cancel", nil), http.StatusConflict, apierror.Conflict)

	// Unsubscribing, signed out, with the link's token.
	token := tokenOf(t, toElise)
	rec = unsubscribe(t, api, http.MethodGet, token)
	requireStatus(t, rec, http.StatusOK)
	if u := decode[oapi.Unsubscription](t, rec); u.FromName != "Example Office" || u.Language != oapi.UnsubscriptionLanguageFr || u.Unsubscribed {
		t.Errorf("looked up = %+v", u)
	}
	if c := getPerson(t, api, staff, tenant, elise.Id).Consent; c.Email != oapi.OptedIn {
		t.Errorf("looking the link up changed consent: %+v", c)
	}
	// The one-click form, as a mail program sends it.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/unsubscribe?"+url.Values{"token": {token}}.Encode(),
		strings.NewReader("List-Unsubscribe=One-Click"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	oneClick := httptest.NewRecorder()
	api.ServeHTTP(oneClick, req)
	requireStatus(t, oneClick, http.StatusOK)
	if u := decode[oapi.Unsubscription](t, oneClick); !u.Unsubscribed {
		t.Errorf("unsubscribed = %+v", u)
	}
	rec = unsubscribe(t, api, http.MethodPost, token)
	requireStatus(t, rec, http.StatusOK)
	if u := decode[oapi.Unsubscription](t, rec); !u.Unsubscribed {
		t.Errorf("again = %+v", u)
	}
	if c := getPerson(t, api, staff, tenant, elise.Id).Consent; c.Email != oapi.OptedOut {
		t.Errorf("after unsubscribing = %+v", c)
	}
	changes := consentHistory(t, api, staff, tenant, elise.Id, "100")
	var fromLink int
	for _, c := range changes {
		if c.Source == oapi.ConsentSourceUnsubscribeLink {
			fromLink++
			if c.Status != oapi.OptedOut || c.Channel != oapi.ConsentChannelEmail || c.RecordedBy != nil {
				t.Errorf("change = %+v", c)
			}
		}
	}
	if fromLink != 1 {
		t.Errorf("%d changes from the link, want 1: %+v", fromLink, changes)
	}
	for _, bad := range []string{"", "test", "not-a-token", strings.Repeat("A", 43)} {
		requireError(t, unsubscribe(t, api, http.MethodGet, bad), http.StatusNotFound, apierror.NotFound)
		requireError(t, unsubscribe(t, api, http.MethodPost, bad), http.StatusNotFound, apierror.NotFound)
	}

	// What the provider reports.
	recipient := func(e messaging.Email) uuid.UUID { return uuid.MustParse(e.Tags["recipient"]) }
	now := time.Now()
	err := messaging.ApplyEvents(t.Context(), db.App, []messaging.Event{
		{Kind: messaging.EventDelivered, TenantID: tenant, RecipientID: recipient(box.only(t, "sam@example.test")), At: now},
		{Kind: messaging.EventOpened, TenantID: tenant, RecipientID: recipient(box.only(t, "sam@example.test")), At: now},
		{Kind: messaging.EventOpened, TenantID: tenant, RecipientID: recipient(box.only(t, "sam@example.test")), At: now.Add(time.Minute)},
		// A bounce that may pass is the provider's to retry.
		{Kind: messaging.EventBounced, TenantID: tenant, RecipientID: recipient(box.only(t, "sam@example.test")), At: now},
		{Kind: messaging.EventBounced, TenantID: tenant, RecipientID: recipient(toJo), At: now, Permanent: true},
		{Kind: messaging.EventComplained, TenantID: tenant, RecipientID: recipient(toAri), At: now},
		// Unknown, or not this tenant's.
		{Kind: messaging.EventDelivered, TenantID: tenant, RecipientID: uuid.New(), At: now},
		{Kind: messaging.EventDelivered, TenantID: createTenant(t, api, owner, "Example Campaign").Id, RecipientID: recipient(toJo), At: now},
	})
	if err != nil {
		t.Fatal(err)
	}
	stats := getMailing(t, api, staff, tenant, draft.Id).Stats
	if stats.Delivered != 1 || stats.Opened != 1 || stats.Bounced != 1 || stats.Complained != 1 || stats.Unsubscribed != 1 || stats.Clicked != 0 {
		t.Errorf("stats = %+v", stats)
	}
	// A complaint withdraws consent; a bounce does not.
	if c := getPerson(t, api, staff, tenant, ari.Id).Consent; c.Email != oapi.OptedOut {
		t.Errorf("Ari after complaining = %+v", c)
	}
	if c := getPerson(t, api, staff, tenant, jo.Id).Consent; c.Email != oapi.OptedIn {
		t.Errorf("Jo after bouncing = %+v", c)
	}

	// The next mailing, to everyone who has not opted out: Kim now, but
	// not Élise or Ari, who opted out, Jo, whose address bounced, or Lee.
	optIn(jo.Id)
	notice := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Office hours", "require_opt_in": false,
		"en": map[string]any{"subject": "Office hours", "body": "We are open on Fridays."},
	})
	if notice.RequireOptIn {
		t.Errorf("notice = %+v", notice)
	}
	// The count leaves out the bounced and complained addresses too:
	// Kim and Sam, not Jo, who opted in again but whose address bounced.
	audience := func(id uuid.UUID) oapi.MailingAudience {
		t.Helper()
		rec := call(t, api, staff, http.MethodGet, mailingPath(tenant, id)+"/audience", nil)
		requireStatus(t, rec, http.StatusOK)
		return decode[oapi.MailingAudience](t, rec)
	}
	if a := audience(notice.Id); a != (oapi.MailingAudience{Count: 2, En: 2}) {
		t.Errorf("notice's audience = %+v, want Kim and Sam, in English", a)
	}
	// With opt-in required, only the suppression keeps Jo out: Sam alone
	// (a bounce that may pass suppresses nothing).
	optedIn := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Opted in", "en": map[string]any{"subject": "Opted in", "body": "Hello."},
	})
	if a := audience(optedIn.Id); a != (oapi.MailingAudience{Count: 1, En: 1}) {
		t.Errorf("opted-in audience = %+v, want Sam alone", a)
	}
	requireStatus(t, call(t, api, staff, http.MethodDelete, mailingPath(tenant, optedIn.Id), nil), http.StatusNoContent)
	before := box.count()
	sendMailing(t, api, owner, tenant, notice.Id)
	if n := waitForMailing(t, api, staff, tenant, notice.Id); n.Status != oapi.MailingStatusSent || *n.RecipientCount != 2 {
		t.Errorf("notice = %+v", n)
	}
	if box.count() != before+2 || len(box.to("kim@example.test")) != 1 || len(box.to("sam@example.test")) != 2 {
		t.Errorf("the notice went to the wrong people")
	}
	// Kim's language is unknown and only English was written.
	if got := box.only(t, "kim@example.test").Subject; got != "Office hours" {
		t.Errorf("to Kim = %q", got)
	}

	// A mailing to a list goes only to the list.
	english := makeList(t, api, staff, tenant, "English", map[string]any{"language": "en"})
	listed := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Newsletter", "list_id": english.Id, "en": map[string]any{"subject": "Newsletter", "body": "News."},
	})
	if listed.ListId == nil || *listed.ListId != english.Id {
		t.Errorf("listed = %+v", listed)
	}
	sendMailing(t, api, admin, tenant, listed.Id)
	if n := waitForMailing(t, api, staff, tenant, listed.Id); *n.RecipientCount != 1 || len(box.to("sam@example.test")) != 3 {
		t.Errorf("the newsletter went to %d people", *n.RecipientCount)
	}

	// No one left to send to.
	nobody := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Nobody", "list_id": makeList(t, api, staff, tenant, "French", map[string]any{"language": "fr"}).Id,
		"fr": map[string]any{"subject": "Nouvelles", "body": "Des nouvelles."},
	})
	requireError(t, call(t, api, admin, http.MethodPost, mailingPath(tenant, nobody.Id)+"/send", nil), http.StatusConflict, apierror.NoRecipients)
	if m := getMailing(t, api, staff, tenant, nobody.Id); m.Status != oapi.MailingStatusDraft {
		t.Errorf("after no recipients = %+v", m)
	}

	// Listing, a page at a time, newest first.
	rec = call(t, api, staff, http.MethodGet, mailingsPath(tenant)+"?limit=2", nil)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.MailingPage](t, rec)
	if len(page.Data) != 2 || page.Data[0].Id != nobody.Id || page.Data[1].Id != listed.Id || page.Page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	rec = call(t, api, staff, http.MethodGet, mailingsPath(tenant)+"?limit=2&cursor="+url.QueryEscape(*page.Page.NextCursor), nil)
	requireStatus(t, rec, http.StatusOK)
	if page = decode[oapi.MailingPage](t, rec); len(page.Data) != 2 || page.Data[1].Id != draft.Id || page.Data[1].Stats.Sent != 4 {
		t.Errorf("second page = %+v", page)
	}
	requireError(t, call(t, api, staff, http.MethodGet, mailingsPath(tenant)+"?cursor=nope", nil), http.StatusBadRequest, apierror.InvalidCursor)

	// What was recorded.
	var actions []string
	for _, a := range auditActions(t, tenant, owner) {
		if strings.HasPrefix(a, "mail") {
			actions = append(actions, a)
		}
	}
	want := []string{
		"mail_settings.updated by " + admin.id.String(),
		"mailing.sent by " + admin.id.String() + ` {"recipients": 4, "require_opt_in": true}`,
		"mailing.sent by " + owner.id.String() + ` {"recipients": 2, "require_opt_in": false}`,
		"mailing.sent by " + admin.id.String() + ` {"list_id": "` + english.Id.String() + `", "recipients": 1, "require_opt_in": true}`,
	}
	if !slices.Equal(actions, want) {
		t.Errorf("audit =\n%s\nwant\n%s", strings.Join(actions, "\n"), strings.Join(want, "\n"))
	}
}

func TestMailingDrafts(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff, volunteer := tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id
	list := makeList(t, api, staff, tenant, "Everyone with email", map[string]any{"has_email": true})

	m := createMailing(t, api, staff, tenant, map[string]any{"name": "  Spring update  ", "list_id": list.Id})
	if m.Name != "Spring update" || m.En != nil || m.Fr != nil || m.ListId == nil {
		t.Errorf("created = %+v", m)
	}
	// A draft with nothing written yet can still be counted, as if written
	// in both languages.
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin", "language": "fr", "emails": []string{"robin@example.test"}})
	rec := call(t, api, staff, http.MethodGet, mailingPath(tenant, m.Id)+"/audience", nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.MailingAudience](t, rec); a != (oapi.MailingAudience{}) {
		t.Errorf("audience with no one opted in = %+v, want none", a)
	}
	requireStatus(t, call(t, api, staff, http.MethodPatch, mailingPath(tenant, m.Id), map[string]any{"require_opt_in": false}), http.StatusOK)
	rec = call(t, api, staff, http.MethodGet, mailingPath(tenant, m.Id)+"/audience", nil)
	requireStatus(t, rec, http.StatusOK)
	if a := decode[oapi.MailingAudience](t, rec); a != (oapi.MailingAudience{Count: 1, Fr: 1}) {
		t.Errorf("audience without opt-in = %+v, want Robin, in French", a)
	}
	requireStatus(t, call(t, api, staff, http.MethodPatch, mailingPath(tenant, m.Id), map[string]any{"require_opt_in": true}), http.StatusOK)

	patch := func(body map[string]any) *httptest.ResponseRecorder {
		return call(t, api, staff, http.MethodPatch, mailingPath(tenant, m.Id), body)
	}
	rec = patch(map[string]any{"en": map[string]any{"subject": "Spring", "body": "Hello\r\nthere"}, "require_opt_in": false})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.En == nil || got.En.Body != "Hello\nthere" || got.RequireOptIn || got.Name != "Spring update" || got.ListId == nil {
		t.Errorf("patched = %+v", got)
	}
	rec = patch(map[string]any{"clear": []string{"en", "list_id"}, "fr": map[string]any{"subject": "Printemps", "body": "Bonjour"}})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Mailing](t, rec); got.En != nil || got.Fr == nil || got.ListId != nil {
		t.Errorf("cleared = %+v", got)
	}
	requireError(t, patch(map[string]any{"clear": []string{"fr"}, "fr": map[string]any{"subject": "a", "body": "b"}}),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, patch(map[string]any{"clear": []string{"name"}}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, patch(map[string]any{"list_id": uuid.New()}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, volunteer, http.MethodPatch, mailingPath(tenant, m.Id), map[string]any{"name": "x"}), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodGet, mailingPath(tenant, m.Id), nil), http.StatusForbidden, apierror.PermissionDenied)

	// A draft is deleted for good from the team's view.
	requireError(t, call(t, api, volunteer, http.MethodDelete, mailingPath(tenant, m.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, staff, http.MethodDelete, mailingPath(tenant, m.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, mailingPath(tenant, m.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, staff, http.MethodDelete, mailingPath(tenant, m.Id), nil), http.StatusNotFound, apierror.NotFound)

	// A mailing whose list is deleted cannot be sent until another is
	// chosen.
	putMailSettings(t, api, tm.people["admin"], tenant)
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	orphan := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Orphan", "list_id": list.Id, "require_opt_in": false, "en": map[string]any{"subject": "s", "body": "b"},
	})
	requireStatus(t, call(t, api, staff, http.MethodDelete, listPath(tenant, list.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, mailingPath(tenant, orphan.Id)+"/audience", nil), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, tm.people["admin"], http.MethodPost, mailingPath(tenant, orphan.Id)+"/send", nil),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	// One with nothing written cannot be sent or tested.
	empty := createMailing(t, api, staff, tenant, map[string]any{"name": "Empty"})
	requireError(t, call(t, api, tm.people["admin"], http.MethodPost, mailingPath(tenant, empty.Id)+"/send", nil),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, call(t, api, tm.people["admin"], http.MethodPost, mailingPath(tenant, empty.Id)+"/test", nil),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
}

func TestMailingsAreThisTenantsOnly(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	m := createMailing(t, api, staff, tenant, townHall)

	// An outsider, and the owner of another tenant asking through theirs.
	outsider := newPlatformAdmin(t, api)
	other := createTenant(t, api, outsider, "Example Campaign")
	putMailSettings(t, api, outsider, other.Id)
	requireError(t, call(t, api, outsider, http.MethodGet, mailingPath(tenant, m.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, outsider, http.MethodGet, mailSettingsPath(tenant), nil), http.StatusNotFound, apierror.NotFound)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, mailingPath(other.Id, m.Id)},
		{http.MethodPatch, mailingPath(other.Id, m.Id)},
		{http.MethodDelete, mailingPath(other.Id, m.Id)},
		{http.MethodPost, mailingPath(other.Id, m.Id) + "/send"},
		{http.MethodPost, mailingPath(other.Id, m.Id) + "/cancel"},
		{http.MethodPost, mailingPath(other.Id, m.Id) + "/test"},
		{http.MethodGet, mailingPath(other.Id, m.Id) + "/audience"},
	} {
		var body any
		if tc.method == http.MethodPatch {
			body = map[string]any{"name": "Taken"}
		}
		requireError(t, call(t, api, outsider, tc.method, tc.path, body), http.StatusNotFound, apierror.NotFound)
	}
	rec := call(t, api, outsider, http.MethodGet, mailingsPath(other.Id), nil)
	requireStatus(t, rec, http.StatusOK)
	if page := decode[oapi.MailingPage](t, rec); len(page.Data) != 0 {
		t.Errorf("the other tenant sees %+v", page.Data)
	}
	// The other tenant's settings are its own.
	rec = call(t, api, staff, http.MethodGet, mailSettingsPath(tenant), nil)
	if s := decode[oapi.MailSettings](t, rec); s.Configured {
		t.Errorf("settings leaked: %+v", s)
	}
	if got := getMailing(t, api, staff, tenant, m.Id); got.Name != "Town hall" {
		t.Errorf("mailing = %+v", got)
	}
}

func TestTestMailing(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	m := createMailing(t, api, staff, tenant, townHall)

	requireError(t, call(t, api, staff, http.MethodPost, mailingPath(tenant, m.Id)+"/test", nil), http.StatusConflict, apierror.MailSettingsRequired)
	putMailSettings(t, api, admin, tenant)
	// The owner signed in with no verified address.
	requireError(t, call(t, api, owner, http.MethodPost, mailingPath(tenant, m.Id)+"/test", nil), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodPost, mailingPath(tenant, uuid.New())+"/test", nil), http.StatusNotFound, apierror.NotFound)

	requireStatus(t, call(t, api, staff, http.MethodPost, mailingPath(tenant, m.Id)+"/test", nil), http.StatusAccepted)
	deadline := time.Now().Add(30 * time.Second)
	for len(box.to("staff@example.test")) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("%d test messages arrived", len(box.to("staff@example.test")))
		}
		time.Sleep(100 * time.Millisecond)
	}
	var subjects []string
	for _, e := range box.to("staff@example.test") {
		subjects = append(subjects, e.Subject)
		if e.Unsubscribe != "" || !strings.Contains(e.Text, "unsubscribe?token=test") {
			t.Errorf("a test message has a real unsubscribe link: %q", e.Unsubscribe)
		}
	}
	slices.Sort(subjects)
	if !slices.Equal(subjects, []string{"[Essai] Assemblée publique", "[Test] Town hall"}) {
		t.Errorf("subjects = %q", subjects)
	}
	// A test sends nothing to anyone else, and the draft stays a draft.
	if box.count() != 2 {
		t.Errorf("%d messages", box.count())
	}
	if got := getMailing(t, api, staff, tenant, m.Id); got.Status != oapi.MailingStatusDraft {
		t.Errorf("after the test = %+v", got)
	}
}

// sendDirectly works a mailing's job in the test, rather than through a
// worker, with the given provider.
func sendDirectly(t *testing.T, box *outbox, args messaging.SendArgs) error {
	t.Helper()
	w := &messaging.SendWorker{DB: db.App, Mailer: box.mailer(), Files: testFiles}
	return w.Work(t.Context(), &river.Job[messaging.SendArgs]{Args: args})
}

// requireEmailableMatchesPeople walks everyone in the tenant both ways,
// with batches of two so the walk crosses batches, and fails unless
// contacts.EachEmailable agrees with contacts.EachPerson: the same people
// in the same order, each with their first address, language and
// consent to email.
func requireEmailableMatchesPeople(t *testing.T, tenantID uuid.UUID, p person) {
	t.Helper()
	var people []contacts.Person
	var light []contacts.Emailable
	err := database.WithTenant(t.Context(), db.App, tenantID, p.id, func(tx pgx.Tx) error {
		if err := contacts.EachPerson(t.Context(), tx, uuid.Nil, 2, func(batch []contacts.Person) error {
			people = append(people, batch...)
			return nil
		}); err != nil {
			return err
		}
		return contacts.EachEmailable(t.Context(), tx, uuid.Nil, 2, func(batch []contacts.Emailable) error {
			light = append(light, batch...)
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(people) < 3 || len(light) != len(people) {
		t.Fatalf("%d people read lightly, %d in full", len(light), len(people))
	}
	for i, full := range people {
		want := contacts.Emailable{ID: full.ID, FirstName: full.FirstName, Language: full.Language, Consent: full.Consent[contacts.ChannelEmail]}
		if len(full.Emails) > 0 {
			want.Email = full.Emails[0]
		}
		if light[i] != want {
			t.Errorf("person %d: read lightly as %+v, want %+v", i, light[i], want)
		}
	}
}

func recipientStatuses(t *testing.T, tenantID uuid.UUID, p person, mailingID uuid.UUID) map[string]int {
	t.Helper()
	out := map[string]int{}
	err := database.WithTenant(t.Context(), db.App, tenantID, p.id, func(tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT status, count(*) FROM mailing_recipients WHERE mailing_id = $1 GROUP BY status", mailingID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var status string
			var n int
			if err := rows.Scan(&status, &n); err != nil {
				return err
			}
			out[status] = n
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A provider that goes down delays the rest; a message that may have gone
// is never sent twice; cancelling stops the rest.
func TestMailingDeliveryAndCancel(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		addPerson(t, api, staff, tenant, map[string]any{"first_name": name, "emails": []string{name + "@example.test"}})
	}
	m := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Notice", "require_opt_in": false, "en": map[string]any{"subject": "Notice", "body": "Body"},
	})
	sendMailing(t, api, admin, tenant, m.Id)
	args := messaging.SendArgs{TenantID: tenant, MailingID: m.Id, UserID: admin.id}

	// A worker stopped while sending to one person: it may have gone.
	inTenantAs(t, tenant, admin, `UPDATE mailing_recipients SET status = 'sending', unsubscribe_token_hash = sha256(id::text::bytea)
		WHERE id = (SELECT id FROM mailing_recipients WHERE mailing_id = $1 ORDER BY id LIMIT 1)`, m.Id)

	// The provider takes two, then fails.
	box := &outbox{failAfter: 2}
	if err := sendDirectly(t, box, args); err == nil {
		t.Fatal("no error from a provider that is down")
	}
	if got := recipientStatuses(t, tenant, admin, m.Id); got["sent"] != 2 || got["queued"] != 2 || got["sending"] != 1 {
		t.Errorf("after the failure = %v", got)
	}
	if s := getMailing(t, api, staff, tenant, m.Id); s.Status != oapi.MailingStatusSending || s.Stats.Waiting != 3 || s.Stats.Sent != 2 {
		t.Errorf("mailing = %+v, %+v", s, s.Stats)
	}

	// Cancelling: owners and admins only.
	requireError(t, call(t, api, staff, http.MethodPost, mailingPath(tenant, m.Id)+"/cancel", nil), http.StatusForbidden, apierror.PermissionDenied)
	rec := call(t, api, owner, http.MethodPost, mailingPath(tenant, m.Id)+"/cancel", nil)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.Mailing](t, rec); c.Status != oapi.MailingStatusCancelled || c.Stats.Cancelled != 2 || c.Stats.Sent != 2 || c.FinishedAt == nil {
		t.Errorf("cancelled = %+v, %+v", c, c.Stats)
	}
	requireError(t, call(t, api, owner, http.MethodPost, mailingPath(tenant, m.Id)+"/cancel", nil), http.StatusConflict, apierror.Conflict)
	// The job tried again sends nothing more, and gives up on the one that
	// may have gone.
	box.failAfter = 0
	if err := sendDirectly(t, box, args); err != nil {
		t.Fatal(err)
	}
	if box.count() != 2 {
		t.Errorf("%d sent after cancelling", box.count())
	}
	if got := recipientStatuses(t, tenant, admin, m.Id); got["sent"] != 2 || got["cancelled"] != 2 || got["failed"] != 1 || len(got) != 3 {
		t.Errorf("after cancelling = %v", got)
	}

	// Another, where the provider is back for the retry.
	again := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Again", "require_opt_in": false, "en": map[string]any{"subject": "Again", "body": "Body"},
	})
	sendMailing(t, api, admin, tenant, again.Id)
	args.MailingID = again.Id
	inTenantAs(t, tenant, admin, `UPDATE mailing_recipients SET status = 'sending', unsubscribe_token_hash = sha256(id::text::bytea)
		WHERE id = (SELECT id FROM mailing_recipients WHERE mailing_id = $1 ORDER BY id LIMIT 1)`, again.Id)
	box = &outbox{failAfter: 1}
	if err := sendDirectly(t, box, args); err == nil {
		t.Fatal("no error from a provider that is down")
	}
	box.failAfter = 0
	if err := sendDirectly(t, box, args); err != nil {
		t.Fatal(err)
	}
	if got := recipientStatuses(t, tenant, admin, again.Id); got["sent"] != 4 || got["failed"] != 1 || len(got) != 2 {
		t.Errorf("after the retry = %v", got)
	}
	if box.count() != 4 {
		t.Errorf("%d sent, want 4: the one that may have gone is not sent again", box.count())
	}
	if s := getMailing(t, api, staff, tenant, again.Id); s.Status != oapi.MailingStatusSent || s.Stats.Failed != 1 {
		t.Errorf("mailing = %+v", s)
	}
}

// Someone who is no longer an owner or admin sends no more.
func TestMailingFromSomeoneNoLongerAnAdmin(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	m := createMailing(t, api, staff, tenant, map[string]any{
		"name": "Notice", "require_opt_in": false, "en": map[string]any{"subject": "Notice", "body": "Body"},
	})
	sendMailing(t, api, admin, tenant, m.Id)
	requireStatus(t, call(t, api, owner, http.MethodPatch, memberPath(tenant, tm.ids["admin"]), map[string]any{"role": "staff"}), http.StatusOK)

	box := &outbox{}
	if err := sendDirectly(t, box, messaging.SendArgs{TenantID: tenant, MailingID: m.Id, UserID: admin.id}); err != nil {
		t.Fatal(err)
	}
	if box.count() != 0 {
		t.Errorf("%d sent", box.count())
	}
	if got := getMailing(t, api, staff, tenant, m.Id); got.Status != oapi.MailingStatusCancelled || got.Stats.Cancelled != 1 {
		t.Errorf("mailing = %+v", got)
	}
	var found bool
	for _, a := range auditActions(t, tenant, owner) {
		if strings.HasPrefix(a, "mailing.cancelled by "+uuid.Nil.String()) && strings.Contains(a, `"reason": "not_allowed"`) {
			found = true
		}
	}
	if !found {
		t.Error("the cancellation is not in the audit log")
	}
}
