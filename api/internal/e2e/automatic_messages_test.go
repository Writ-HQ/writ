package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/cases"
	"github.com/Writ-HQ/writ/api/internal/memberships"
	"github.com/Writ-HQ/writ/api/internal/messaging"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func automaticPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/automatic-messages"
}

func listAutomatic(t *testing.T, api http.Handler, as person, tenantID uuid.UUID) map[oapi.AutomaticKind]oapi.AutomaticMessage {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, automaticPath(tenantID), nil)
	requireStatus(t, rec, http.StatusOK)
	out := map[oapi.AutomaticKind]oapi.AutomaticMessage{}
	for _, a := range decode[oapi.AutomaticMessageList](t, rec).Data {
		out[a.Kind] = a
	}
	return out
}

func putAutomatic(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, kind string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, as, http.MethodPut, automaticPath(tenantID)+"/"+kind, body)
}

// runDaily runs a tenant's daily automatic work at noon on its clock
// (America/Toronto, the default), as the worker would.
func runDaily(t *testing.T, box *outbox, tenantID uuid.UUID, kind messaging.AutomaticKind, now time.Time) {
	t.Helper()
	w := &messaging.AutomaticDailyWorker{DB: db.App, Mailer: box.mailer(), Now: func() time.Time { return now },
		QuietCases: func(ctx context.Context, tx pgx.Tx) ([]messaging.QuietCase, error) {
			found, err := cases.QuietAssignedCases(ctx, tx)
			out := make([]messaging.QuietCase, len(found))
			for i, c := range found {
				out[i] = messaging.QuietCase{ID: c.ID, Number: c.Number, AssigneeID: c.AssigneeID, QuietSince: c.QuietSince}
			}
			return out, err
		},
		// As the worker's membershipReminders.
		MembershipReminders: func(ctx context.Context, tx pgx.Tx, today time.Time) ([]messaging.MembershipReminder, error) {
			due, err := memberships.RemindersOn(ctx, tx, today)
			out := make([]messaging.MembershipReminder, len(due))
			for i, d := range due {
				out[i] = messaging.MembershipReminder{PersonID: d.PersonID, NameEN: d.NameEN, NameFR: d.NameFR, EndsOn: d.EndsOn, Occasion: d.Occasion()}
			}
			return out, err
		}}
	if err := w.Work(t.Context(), &river.Job[messaging.AutomaticDailyArgs]{Args: messaging.AutomaticDailyArgs{TenantID: tenantID, Switch: kind}}); err != nil {
		t.Fatal(err)
	}
}

func TestAutomaticMessages(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Every switch starts off; only owners and admins see them.
	all := listAutomatic(t, api, admin, tenant)
	if len(all) != 3 || all[oapi.Welcome].Enabled || all[oapi.Birthday].Enabled || all[oapi.CaseQuiet].Enabled ||
		all[oapi.Welcome].UpdatedAt != nil {
		t.Fatalf("switches = %+v", all)
	}
	for _, p := range []person{staff, volunteer} {
		requireError(t, call(t, api, p, http.MethodGet, automaticPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, putAutomatic(t, api, p, tenant, "case_quiet", map[string]any{"enabled": true}), http.StatusForbidden, apierror.PermissionDenied)
	}

	welcome := map[string]any{
		"enabled": true,
		"en":      map[string]any{"subject": "Welcome {first_name}", "body": "Hello {first_name},\n\nThank you for signing up."},
		"fr":      map[string]any{"subject": "Bienvenue {first_name}", "body": "Bonjour {first_name},\n\nMerci de votre inscription."},
	}
	// Not without the mail settings, and not without a message.
	requireError(t, putAutomatic(t, api, admin, tenant, "welcome", welcome), http.StatusConflict, apierror.MailSettingsRequired)
	putMailSettings(t, api, admin, tenant)
	requireError(t, putAutomatic(t, api, admin, tenant, "welcome", map[string]any{"enabled": true}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, putAutomatic(t, api, admin, tenant, "case_quiet", welcome), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, putAutomatic(t, api, admin, tenant, "welcome", map[string]any{"enabled": false,
		"en": map[string]any{"subject": "Two\nlines", "body": "x"}}), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	rec := putAutomatic(t, api, admin, tenant, "welcome", welcome)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.AutomaticMessage](t, rec); !got.Enabled || got.En == nil || got.Fr == nil || got.UpdatedAt == nil {
		t.Errorf("welcome = %+v", got)
	}

	// Welcome: confirming a signup form sends it, in their language, with
	// their name, an unsubscribe link, and nothing else of theirs.
	form := createSignupForm(t, api, admin, tenant, newsletter)
	lea := map[string]any{"first_name": "Léa", "last_name": "Tremblay", "email": "lea.tremblay@example.test", "language": "fr", "consent": true}
	requireStatus(t, signUp(t, api, form.Key, lea), http.StatusAccepted)
	_, token := linkIn(t, waitForMail(t, box, "lea.tremblay@example.test", 1)[0])
	requireStatus(t, confirmSignup(t, api, http.MethodPost, token), http.StatusOK)
	hello := waitForMail(t, box, "lea.tremblay@example.test", 2)[1]
	if hello.Subject != "Bienvenue Léa" || !strings.Contains(hello.Text, "Bonjour Léa,") || strings.Contains(hello.Text, "Hello") ||
		hello.Unsubscribe == "" || hello.FromName != "Example Office" || hello.Tags["automatic"] != "welcome" {
		t.Errorf("welcome = %+v", hello)
	}
	// Confirming again sends nothing more.
	requireStatus(t, confirmSignup(t, api, http.MethodPost, token), http.StatusOK)
	time.Sleep(500 * time.Millisecond)
	if n := len(box.to("lea.tremblay@example.test")); n != 2 {
		t.Errorf("%d messages after confirming twice, want 2", n)
	}
	// Its unsubscribe link works as a mailing's does.
	requireStatus(t, unsubscribe(t, api, http.MethodPost, tokenOf(t, hello)), http.StatusOK)
	leaRecord := findPeople(t, api, staff, tenant, "Léa")
	if len(leaRecord) != 1 || leaRecord[0].Consent.Email != oapi.OptedOut {
		t.Errorf("after unsubscribing: %+v", leaRecord)
	}

	// Birthdays: a date field, then only people opted in to email.
	field := addField(t, api, admin, tenant, map[string]any{"label": "Birthday", "kind": "date"})
	ward := addField(t, api, admin, tenant, map[string]any{"label": "Ward", "kind": "text"})
	birthday := map[string]any{"enabled": true, "en": map[string]any{"subject": "Happy birthday", "body": "Happy birthday, {first_name}!"}}
	requireError(t, putAutomatic(t, api, admin, tenant, "birthday", birthday), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireError(t, putAutomatic(t, api, admin, tenant, "birthday", with(birthday, map[string]any{"birthday_field_id": ward.Id})),
		http.StatusUnprocessableEntity, apierror.ValidationFailed)
	requireStatus(t, putAutomatic(t, api, admin, tenant, "birthday", with(birthday, map[string]any{"birthday_field_id": field.Id})), http.StatusOK)

	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	y, m, d := time.Now().In(toronto).Date()
	noon := time.Date(y, m, d, 12, 0, 0, 0, toronto)
	born := time.Date(1990, m, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	if m == time.February && d == 29 {
		born = "1992-02-29"
	}
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"},
		"fields": map[string]any{field.Id.String(): born}})
	recordConsent(t, api, staff, tenant, sam.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Riley", "emails": []string{"riley@example.test"},
		"fields": map[string]any{field.Id.String(): born}})

	// At night nothing goes; at noon, Sam's, once however often it runs.
	runDaily(t, box, tenant, messaging.AutomaticBirthday, time.Date(y, m, d, 3, 0, 0, 0, toronto))
	if n := len(box.to("sam@example.test")); n != 0 {
		t.Errorf("%d birthday emails at 3 a.m.", n)
	}
	runDaily(t, box, tenant, messaging.AutomaticBirthday, noon)
	runDaily(t, box, tenant, messaging.AutomaticBirthday, noon.Add(time.Hour))
	if got := box.only(t, "sam@example.test"); got.Subject != "Happy birthday" || !strings.Contains(got.Text, "Happy birthday, Sam!") {
		t.Errorf("birthday = %+v", got)
	}
	if n := len(box.to("riley@example.test")); n != 0 {
		t.Errorf("Riley, never asked, was sent %d birthday emails", n)
	}

	// Case reminders go to whoever is assigned a case that went quiet,
	// once, and say nothing of the person or the case's subject.
	requireStatus(t, putAutomatic(t, api, owner, tenant, "case_quiet", map[string]any{"enabled": true}), http.StatusOK)
	c := openCase(t, api, staff, tenant, map[string]any{"person_id": sam.Id, "summary": "Passport renewal", "assignee_id": staff.id})
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE cases SET last_activity_at = now() - interval '15 days' WHERE id = $1", c.Id); err != nil {
		t.Fatal(err)
	}
	runDaily(t, box, tenant, messaging.AutomaticCaseQuiet, noon)
	runDaily(t, box, tenant, messaging.AutomaticCaseQuiet, noon)
	reminder := box.only(t, "staff@example.test")
	number := strconv.Itoa(int(c.Number))
	if !strings.Contains(reminder.Subject, "#"+number) || !strings.Contains(reminder.Text, "/en/app/casework/"+c.Id.String()) ||
		!strings.Contains(reminder.Text, "/fr/app/casework/"+c.Id.String()) || reminder.Unsubscribe != "" ||
		strings.Contains(reminder.Text, "Passport") || strings.Contains(reminder.Text, "Sam") {
		t.Errorf("reminder = %+v", reminder)
	}

	// The settings count what went out; each send is in the audit log,
	// naming the switch and nobody's details.
	all = listAutomatic(t, api, admin, tenant)
	if all[oapi.Welcome].SentLast30Days != 1 || all[oapi.Birthday].SentLast30Days != 1 || all[oapi.CaseQuiet].SentLast30Days != 1 {
		t.Errorf("counts = %+v", all)
	}
	sent := 0
	for _, a := range auditActions(t, tenant, owner) {
		if strings.Contains(a, "@example.test") || strings.Contains(a, "Léa") || strings.Contains(a, "Sam") {
			t.Errorf("personal data in the audit log: %s", a)
		}
		if strings.HasPrefix(a, "automatic_message.sent by "+uuid.Nil.String()) {
			sent++
		}
	}
	if sent != 3 {
		t.Errorf("%d sends in the audit log, want 3", sent)
	}

	// Turning a switch off stops it.
	requireStatus(t, putAutomatic(t, api, admin, tenant, "birthday", with(birthday, map[string]any{"enabled": false, "birthday_field_id": field.Id})), http.StatusOK)
	other := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo", "emails": []string{"jo@example.test"},
		"fields": map[string]any{field.Id.String(): born}})
	recordConsent(t, api, staff, tenant, other.Id, map[string]any{"channel": "email", "status": "opted_in", "source": "in_person"})
	runDaily(t, box, tenant, messaging.AutomaticBirthday, noon)
	if n := len(box.to("jo@example.test")); n != 0 {
		t.Errorf("a switched-off birthday email went: %d", n)
	}

	// An unknown switch is not found; another workspace's are not seen.
	requireError(t, putAutomatic(t, api, admin, tenant, "anniversary", map[string]any{"enabled": false}), http.StatusNotFound, apierror.NotFound)
	elsewhere := newTeam(t, api)
	requireError(t, call(t, api, admin, http.MethodGet, automaticPath(elsewhere.tenant.Id), nil), http.StatusNotFound, apierror.NotFound)
	if got := listAutomatic(t, api, elsewhere.people["admin"], elsewhere.tenant.Id); got[oapi.Welcome].Enabled || got[oapi.Birthday].Enabled {
		t.Errorf("another workspace's switches = %+v", got)
	}
}
