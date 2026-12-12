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
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/gatherings"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

func eventsPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/events"
}

func eventPath(tenantID, id uuid.UUID) string {
	return eventsPath(tenantID) + "/" + id.String()
}

// eventBody is an event from in hours to in hours plus two.
func eventBody(title string, in time.Duration) map[string]any {
	start := time.Now().Add(in).UTC().Truncate(time.Second)
	return map[string]any{
		"title_en": title, "place": "Example Community Centre, 1 Example Street",
		"starts_at": start.Format(time.RFC3339), "ends_at": start.Add(2 * time.Hour).Format(time.RFC3339),
	}
}

func addEvent(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.Event {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, eventsPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.Event](t, rec)
}

func getEvent(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) oapi.Event {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, eventPath(tenantID, id), nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.Event](t, rec)
}

func eventRsvps(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) []oapi.EventRsvp {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, eventPath(tenantID, id)+"/rsvps", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.EventRsvpList](t, rec).Data
}

func addRsvp(t *testing.T, api http.Handler, as person, tenantID, eventID, personID uuid.UUID, waitlist bool) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, as, http.MethodPost, eventPath(tenantID, eventID)+"/rsvps", map[string]any{"person_id": personID, "waitlist": waitlist})
}

func setRsvp(t *testing.T, api http.Handler, as person, tenantID, eventID, rsvpID uuid.UUID, status string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, as, http.MethodPatch, eventPath(tenantID, eventID)+"/rsvps/"+rsvpID.String(), map[string]any{"status": status})
}

func rsvpOf(t *testing.T, rsvps []oapi.EventRsvp, personID uuid.UUID) oapi.EventRsvp {
	t.Helper()
	for _, r := range rsvps {
		if r.Person.Id == personID && r.Status != oapi.EventRsvpStatusCancelled {
			return r
		}
	}
	t.Fatalf("no live answer from %s in %+v", personID, rsvps)
	return oapi.EventRsvp{}
}

var eventConfirmLink = regexp.MustCompile(`https://app\.example\.test/(en|fr)/events/confirm\?token=([A-Za-z0-9_-]+)`)

func publicEvent(t *testing.T, api http.Handler, key string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodGet, "/v1/event?"+url.Values{"key": {key}}.Encode(), nil)
}

func rsvpPublicly(t *testing.T, api http.Handler, key string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, http.MethodPost, "/v1/event/rsvp?"+url.Values{"key": {key}}.Encode(), body)
}

func confirmRsvp(t *testing.T, api http.Handler, method, token string) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, api, person{}, method, "/v1/event/confirm?"+url.Values{"token": {token}}.Encode(), nil)
}

func TestEvents(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	// Every kind of workspace has events: an office here.
	tm := newTeam(t, api)
	owner, admin, staff, volunteer := tm.people["owner"], tm.people["admin"], tm.people["staff"], tm.people["volunteer"]
	tenant := tm.tenant.Id

	// Staff add events; volunteers see none. What is checked.
	requireError(t, call(t, api, volunteer, http.MethodGet, eventsPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireError(t, call(t, api, volunteer, http.MethodPost, eventsPath(tenant), eventBody("x", time.Hour)), http.StatusForbidden, apierror.PermissionDenied)
	for field, body := range map[string]map[string]any{
		"title_en":   with(eventBody("x", time.Hour), map[string]any{"title_en": " "}),
		"place":      with(eventBody("x", time.Hour), map[string]any{"place": "Town\nhall"}),
		"online_url": with(eventBody("x", time.Hour), map[string]any{"online_url": "http://meet.example.test/town-hall"}),
		"ends_at":    with(eventBody("x", time.Hour), map[string]any{"ends_at": time.Now().Add(9 * 24 * time.Hour).UTC().Format(time.RFC3339)}),
		"capacity":   with(eventBody("x", time.Hour), map[string]any{"capacity": 0}),
	} {
		body := requireError(t, call(t, api, staff, http.MethodPost, eventsPath(tenant), body), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, body.Details)
		}
	}
	// A public event needs the mail settings.
	requireError(t, call(t, api, staff, http.MethodPost, eventsPath(tenant), with(eventBody("x", time.Hour), map[string]any{"public": true})),
		http.StatusConflict, apierror.MailSettingsRequired)
	// Its emails go in the workspace's name, from its settings.
	putMailSettings(t, api, admin, tenant)
	e := addEvent(t, api, staff, tenant, with(eventBody(" Town hall ", 48*time.Hour), map[string]any{
		"title_fr": "Assemblée publique", "capacity": 2, "online_url": "https://meet.example.test/town-hall",
	}))
	if e.TitleEn == nil || *e.TitleEn != "Town hall" || e.Capacity == nil || *e.Capacity != 2 || e.Public || len(e.PublicKey) != 12 ||
		e.Going != 0 || e.CancelledAt != nil {
		t.Errorf("event = %+v", e)
	}

	// Two places: Alex and Robin go, Sam waits.
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "emails": []string{"alex@example.test"}})
	robin := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin", "emails": []string{"robin@example.test"}, "language": "fr"})
	sam := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam", "emails": []string{"sam@example.test"}})
	requireError(t, addRsvp(t, api, volunteer, tenant, e.Id, alex.Id, false), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, addRsvp(t, api, staff, tenant, e.Id, alex.Id, false), http.StatusCreated)
	requireError(t, addRsvp(t, api, staff, tenant, e.Id, alex.Id, false), http.StatusConflict, apierror.Conflict)
	requireStatus(t, addRsvp(t, api, staff, tenant, e.Id, robin.Id, false), http.StatusCreated)
	requireError(t, addRsvp(t, api, staff, tenant, e.Id, sam.Id, false), http.StatusConflict, apierror.EventFull)
	rec := addRsvp(t, api, staff, tenant, e.Id, sam.Id, true)
	requireStatus(t, rec, http.StatusCreated)
	if r := decode[oapi.EventRsvp](t, rec); r.Status != oapi.EventRsvpStatusWaitlisted || r.Source != oapi.EventRsvpSourceTeam || r.AddedBy == nil {
		t.Errorf("sam = %+v", r)
	}
	requireError(t, addRsvp(t, api, staff, tenant, e.Id, uuid.New(), true), http.StatusUnprocessableEntity, apierror.ValidationFailed)
	if got := getEvent(t, api, staff, tenant, e.Id); got.Going != 2 || got.Waitlisted != 1 {
		t.Errorf("going %d, waitlisted %d", got.Going, got.Waitlisted)
	}
	// Capacity cannot fall below the places taken.
	requireError(t, call(t, api, staff, http.MethodPut, eventPath(tenant, e.Id), with(eventBody("Town hall", 48*time.Hour), map[string]any{"capacity": 1})),
		http.StatusConflict, apierror.Conflict)

	// Robin cannot come: Sam takes the place and is told.
	rsvps := eventRsvps(t, api, staff, tenant, e.Id)
	requireStatus(t, setRsvp(t, api, staff, tenant, e.Id, rsvpOf(t, rsvps, robin.Id).Id, "cancelled"), http.StatusOK)
	rsvps = eventRsvps(t, api, staff, tenant, e.Id)
	if s := rsvpOf(t, rsvps, sam.Id); s.Status != oapi.EventRsvpStatusGoing || s.PromotedAt == nil {
		t.Errorf("sam after robin cancelled = %+v", s)
	}
	promoted := waitForMail(t, box, "sam@example.test", 1)[0]
	if promoted.Subject != "A place opened up: Town hall" || !strings.Contains(promoted.Text, "https://meet.example.test/town-hall") {
		t.Errorf("promotion = %+v", promoted)
	}
	// Robin wants the place back, but it is full; more room lets them in.
	var robinID uuid.UUID
	for _, r := range rsvps {
		if r.Person.Id == robin.Id {
			robinID = r.Id
		}
	}
	requireError(t, setRsvp(t, api, staff, tenant, e.Id, robinID, "going"), http.StatusConflict, apierror.EventFull)
	requireStatus(t, setRsvp(t, api, staff, tenant, e.Id, robinID, "waitlisted"), http.StatusOK)
	rec = call(t, api, staff, http.MethodPut, eventPath(tenant, e.Id), with(eventBody("Town hall", 48*time.Hour), map[string]any{
		"title_fr": "Assemblée publique", "capacity": 3, "online_url": "https://meet.example.test/town-hall",
	}))
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Event](t, rec); got.Going != 3 || got.Waitlisted != 0 {
		t.Errorf("after more room: going %d, waitlisted %d", got.Going, got.Waitlisted)
	}
	if fr := waitForMail(t, box, "robin@example.test", 1)[0]; fr.Subject != "Une place s’est libérée : Assemblée publique" {
		t.Errorf("robin's message = %+v", fr)
	}
	// Checking in waits for the event to start.
	requireError(t, setRsvp(t, api, staff, tenant, e.Id, rsvpOf(t, rsvps, alex.Id).Id, "attended"), http.StatusConflict, apierror.Conflict)
	requireStatus(t, setRsvp(t, api, staff, tenant, e.Id, rsvpOf(t, rsvps, alex.Id).Id, "maybe"), http.StatusBadRequest)

	// The reminder goes once, to those going, the day before.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE events SET starts_at = now() + interval '3 hours', ends_at = now() + interval '5 hours' WHERE id = $1", e.Id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := pgx.BeginFunc(t.Context(), db.App, func(tx pgx.Tx) error {
			_, err := inserter(t).InsertTx(t.Context(), tx, gatherings.RemindersArgs{TenantID: tenant, EventID: e.Id}, nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	reminder := waitForMail(t, box, "alex@example.test", 1)[0]
	if reminder.Subject != "Reminder: Town hall" || !strings.Contains(reminder.Text, "Example Community Centre") {
		t.Errorf("reminder = %+v", reminder)
	}
	waitForMail(t, box, "sam@example.test", 2)
	time.Sleep(300 * time.Millisecond)
	if got := len(box.to("alex@example.test")); got != 1 {
		t.Errorf("alex got %d messages, want one reminder", got)
	}

	// An event under way: check in, mark a no-show.
	live := addEvent(t, api, staff, tenant, eventBody("Open house", -time.Hour))
	requireStatus(t, addRsvp(t, api, staff, tenant, live.Id, alex.Id, false), http.StatusCreated)
	requireStatus(t, addRsvp(t, api, staff, tenant, live.Id, sam.Id, false), http.StatusCreated)
	liveRsvps := eventRsvps(t, api, staff, tenant, live.Id)
	rec = setRsvp(t, api, staff, tenant, live.Id, rsvpOf(t, liveRsvps, alex.Id).Id, "attended")
	requireStatus(t, rec, http.StatusOK)
	if r := decode[oapi.EventRsvp](t, rec); r.Status != oapi.EventRsvpStatusAttended || r.StatusChangedBy == nil || r.StatusChangedAt == nil {
		t.Errorf("checked in = %+v", r)
	}
	requireStatus(t, setRsvp(t, api, staff, tenant, live.Id, rsvpOf(t, liveRsvps, sam.Id).Id, "no_show"), http.StatusOK)
	// Past events are listed apart, latest first.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE events SET starts_at = now() - interval '3 hours', ends_at = now() - interval '1 hour' WHERE id = $1", live.Id); err != nil {
		t.Fatal(err)
	}
	for when, want := range map[string][]uuid.UUID{"": {e.Id}, "upcoming": {e.Id}, "past": {live.Id}} {
		query := ""
		if when != "" {
			query = "?when=" + when
		}
		rec := call(t, api, staff, http.MethodGet, eventsPath(tenant)+query, nil)
		requireStatus(t, rec, http.StatusOK)
		var got []uuid.UUID
		for _, x := range decode[oapi.EventPage](t, rec).Data {
			got = append(got, x.Id)
		}
		if !equalIDs(got, want) {
			t.Errorf("when %q: %v, want %v", when, got, want)
		}
	}
	requireStatus(t, call(t, api, staff, http.MethodGet, eventsPath(tenant)+"?when=soon", nil), http.StatusBadRequest)
	// A finished event takes no one new and cannot be cancelled.
	requireError(t, addRsvp(t, api, staff, tenant, live.Id, robin.Id, false), http.StatusConflict, apierror.Conflict)
	requireError(t, call(t, api, staff, http.MethodPost, eventPath(tenant, live.Id)+"/cancel", map[string]any{"notify": true}), http.StatusConflict, apierror.Conflict)

	// A person's events, and their timeline.
	rec = call(t, api, staff, http.MethodGet, personPath(tenant, alex.Id)+"/events", nil)
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.PersonEventPage](t, rec).Data; len(got) != 2 || got[0].EventId != e.Id || got[1].Status != oapi.EventRsvpStatusAttended {
		t.Errorf("alex's events = %+v", got)
	}
	requireError(t, call(t, api, volunteer, http.MethodGet, personPath(tenant, alex.Id)+"/events", nil), http.StatusForbidden, apierror.PermissionDenied)
	items := timelineOf(t, api, staff, tenant, alex.Id, url.Values{"show": {"events"}})
	if len(items) != 2 || items[0].Kind != oapi.TimelineItemKindEventRsvp || items[0].Event == nil {
		t.Errorf("timeline = %+v", items)
	}

	// Cancelling tells those going.
	requireError(t, call(t, api, volunteer, http.MethodPost, eventPath(tenant, e.Id)+"/cancel", nil), http.StatusForbidden, apierror.PermissionDenied)
	rec = call(t, api, staff, http.MethodPost, eventPath(tenant, e.Id)+"/cancel", map[string]any{"notify": true})
	requireStatus(t, rec, http.StatusOK)
	if got := decode[oapi.Event](t, rec); got.CancelledAt == nil {
		t.Errorf("cancelled = %+v", got)
	}
	if c := waitForMail(t, box, "alex@example.test", 2)[1]; c.Subject != "Cancelled: Town hall" || strings.Contains(c.Text, "meet.example.test") {
		t.Errorf("cancellation = %+v", c)
	}
	requireError(t, call(t, api, staff, http.MethodPost, eventPath(tenant, e.Id)+"/cancel", nil), http.StatusConflict, apierror.Conflict)
	requireError(t, addRsvp(t, api, staff, tenant, e.Id, robin.Id, false), http.StatusConflict, apierror.Conflict)

	// Deleting is owners' and admins'.
	requireError(t, call(t, api, staff, http.MethodDelete, eventPath(tenant, e.Id), nil), http.StatusForbidden, apierror.PermissionDenied)
	requireStatus(t, call(t, api, admin, http.MethodDelete, eventPath(tenant, e.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, staff, http.MethodGet, eventPath(tenant, e.Id), nil), http.StatusNotFound, apierror.NotFound)

	// Another workspace's event is not there.
	other := newTeamOfKind(t, api, "Example Group", oapi.TenantKindAdvocacy)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, eventPath(other.tenant.Id, live.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, other.people["owner"], http.MethodGet, eventPath(tenant, live.Id), nil), http.StatusNotFound, apierror.NotFound)

	actions := strings.Join(auditActions(t, tenant, owner), "\n")
	for _, want := range []string{"event.created", "event.updated", "event.cancelled", "event.deleted", "event_rsvp.created",
		"event_rsvp.status_changed", "event_rsvp.promoted"} {
		if !strings.Contains(actions, want) {
			t.Errorf("audit log has no %s:\n%s", want, actions)
		}
	}
}

func TestAnsweringAnEvent(t *testing.T) {
	api := newAPI(t, auth.Options{})
	box := startMailWorker(t)
	tm := newTeamOfKind(t, api, "Example Library Friends", oapi.TenantKindCharity)
	admin, staff := tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	putMailSettings(t, api, admin, tenant)
	e := addEvent(t, api, staff, tenant, with(eventBody("Book sale", 72*time.Hour), map[string]any{
		"title_fr": "Vente de livres", "capacity": 1, "public": true, "online_url": "https://meet.example.test/book-sale",
	}))
	private := addEvent(t, api, staff, tenant, eventBody("Board meeting", 72*time.Hour))

	rec := publicEvent(t, api, e.PublicKey)
	requireStatus(t, rec, http.StatusOK)
	page := decode[oapi.PublicEvent](t, rec)
	if page.TitleFr == nil || *page.TitleFr != "Vente de livres" || page.PlacesLeft == nil || *page.PlacesLeft != 1 || !page.Online ||
		page.Organisation.Name != "Example Office" || page.TimeZone != "America/Toronto" || page.Cancelled {
		t.Errorf("page = %+v", page)
	}
	if body := rec.Body.String(); strings.Contains(body, "meet.example.test") || strings.Contains(body, e.Id.String()) {
		t.Errorf("the page shows the link or the event's id: %s", body)
	}
	for _, key := range []string{private.PublicKey, "", "nonsense", "abcdefghjkmn"} {
		requireStatus(t, publicEvent(t, api, key), http.StatusNotFound)
	}

	lea := map[string]any{"first_name": "Léa", "last_name": "Tremblay", "email": "lea.tremblay@example.test", "language": "fr"}
	for field, change := range map[string]map[string]any{
		"email":    {"email": "lea.tremblay"},
		"language": {"language": "de"},
	} {
		body := requireError(t, rsvpPublicly(t, api, e.PublicKey, with(lea, change)), http.StatusUnprocessableEntity, apierror.ValidationFailed)
		if body.Details == nil || (*body.Details)[0].Field == nil || *(*body.Details)[0].Field != field {
			t.Errorf("%s: details = %+v", field, body.Details)
		}
	}

	// Answering sends a link; no one is added and no place is held yet.
	requireStatus(t, rsvpPublicly(t, api, e.PublicKey, lea), http.StatusAccepted)
	mail := waitForMail(t, box, "lea.tremblay@example.test", 1)[0]
	m := eventConfirmLink.FindStringSubmatch(mail.Text)
	if m == nil || m[1] != "fr" || mail.Subject != "Confirmez votre présence : Vente de livres" || strings.Contains(mail.Text, "Léa") || //nolint:misspell // French
		strings.Contains(mail.Text, "meet.example.test") {
		t.Fatalf("message = %+v", mail)
	}
	token := m[2]
	if got := getEvent(t, api, staff, tenant, e.Id); got.Going != 0 || len(findPeople(t, api, staff, tenant, "Léa")) != 0 {
		t.Errorf("before confirming: %d going", got.Going)
	}
	// Answering again within a day, or as a program, sends nothing more.
	requireStatus(t, rsvpPublicly(t, api, e.PublicKey, with(lea, map[string]any{"email": "LEA.Tremblay@example.test"})), http.StatusAccepted)
	requireStatus(t, rsvpPublicly(t, api, e.PublicKey, with(lea, map[string]any{"email": "bot@example.test", "website": "https://spam.example.test"})), http.StatusAccepted)

	// Reading the link changes nothing; confirming adds Léa, going, with
	// no consent, as she did not tick the box. She is emailed the link to
	// join.
	rec = confirmRsvp(t, api, http.MethodGet, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.EventRsvpConfirmation](t, rec); c.Status != oapi.EventRsvpConfirmationStatusPending || c.Title != "Vente de livres" {
		t.Errorf("confirmation = %+v", c)
	}
	rec = confirmRsvp(t, api, http.MethodPost, token)
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.EventRsvpConfirmation](t, rec); c.Status != oapi.EventRsvpConfirmationStatusGoing {
		t.Errorf("confirmation = %+v", c)
	}
	found := findPeople(t, api, staff, tenant, "Léa")
	if len(found) != 1 {
		t.Fatalf("%d people named Léa", len(found))
	}
	if history := consentHistory(t, api, staff, tenant, found[0].Id, "50"); len(history) != 0 {
		t.Errorf("consent recorded without the box ticked: %+v", history)
	}
	going := waitForMail(t, box, "lea.tremblay@example.test", 2)[1]
	if going.Subject != "Votre présence est confirmée : Vente de livres" || !strings.Contains(going.Text, "https://meet.example.test/book-sale") { //nolint:misspell // French
		t.Errorf("going = %+v", going)
	}
	requireStatus(t, confirmRsvp(t, api, http.MethodPost, token), http.StatusOK)
	if got := getEvent(t, api, staff, tenant, e.Id); got.Going != 1 {
		t.Errorf("%d going after following the link twice", got.Going)
	}
	if rsvps := eventRsvps(t, api, staff, tenant, e.Id); len(rsvps) != 1 || rsvps[0].Source != oapi.EventRsvpSourcePublic || rsvps[0].Person.Id != found[0].Id {
		t.Errorf("answers = %+v", rsvps)
	}

	// The one place is taken: Sam, who ticks the box, goes on the
	// waitlist, on the person already there with the address.
	if page := decode[oapi.PublicEvent](t, publicEvent(t, api, e.PublicKey)); page.PlacesLeft == nil || *page.PlacesLeft != 0 {
		t.Errorf("places left = %v", page.PlacesLeft)
	}
	existing := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Samuel", "emails": []string{"sam@example.test"}})
	sam := map[string]any{"first_name": "Sam", "email": "sam@example.test", "language": "en", "keep_informed": true}
	requireStatus(t, rsvpPublicly(t, api, e.PublicKey, sam), http.StatusAccepted)
	sm := eventConfirmLink.FindStringSubmatch(waitForMail(t, box, "sam@example.test", 1)[0].Text)
	rec = confirmRsvp(t, api, http.MethodPost, sm[2])
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.EventRsvpConfirmation](t, rec); c.Status != oapi.EventRsvpConfirmationStatusWaitlisted {
		t.Errorf("sam's confirmation = %+v", c)
	}
	if got := findPeople(t, api, staff, tenant, "Sam"); len(got) != 0 {
		t.Errorf("a second Sam was added: %+v", got)
	}
	if history := consentHistory(t, api, staff, tenant, existing.Id, "50"); len(history) != 1 || history[0].Source != oapi.ConsentSourceEvent {
		t.Errorf("sam's consent = %+v", history)
	}
	if w := waitForMail(t, box, "sam@example.test", 2)[1]; w.Subject != "You are on the waitlist: Book sale" || strings.Contains(w.Text, "meet.example.test") {
		t.Errorf("waitlisted = %+v", w)
	}
	// Answering again later: the answer they had stands.
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE event_rsvps SET created_at = now() - interval '2 days'"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, rsvpPublicly(t, api, e.PublicKey, sam), http.StatusAccepted)
	again := eventConfirmLink.FindStringSubmatch(waitForMail(t, box, "sam@example.test", 3)[2].Text)
	rec = confirmRsvp(t, api, http.MethodPost, again[2])
	requireStatus(t, rec, http.StatusOK)
	if c := decode[oapi.EventRsvpConfirmation](t, rec); c.Status != oapi.EventRsvpConfirmationStatusWaitlisted {
		t.Errorf("answering twice = %+v", c)
	}
	if got := getEvent(t, api, staff, tenant, e.Id); got.Going != 1 || got.Waitlisted != 1 {
		t.Errorf("going %d, waitlisted %d", got.Going, got.Waitlisted)
	}

	// Links that are not Writ's or that ran out find nothing; a cancelled
	// event's page says so and takes no answers.
	for _, bad := range []string{"", "nonsense", strings.Repeat("A", 43)} {
		requireStatus(t, confirmRsvp(t, api, http.MethodGet, bad), http.StatusNotFound)
	}
	requireStatus(t, rsvpPublicly(t, api, e.PublicKey, map[string]any{"first_name": "Ola", "email": "ola@example.test", "language": "en"}), http.StatusAccepted)
	om := eventConfirmLink.FindStringSubmatch(waitForMail(t, box, "ola@example.test", 1)[0].Text)
	if _, err := db.Superuser.Exec(t.Context(), "UPDATE event_rsvps SET pending_until = now() - interval '1 minute' WHERE email = 'ola@example.test'"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, confirmRsvp(t, api, http.MethodPost, om[2]), http.StatusNotFound)
	requireStatus(t, rsvpPublicly(t, api, e.PublicKey, map[string]any{"first_name": "Pat", "email": "pat@example.test", "language": "en"}), http.StatusAccepted)
	pm := eventConfirmLink.FindStringSubmatch(waitForMail(t, box, "pat@example.test", 1)[0].Text)
	requireStatus(t, call(t, api, staff, http.MethodPost, eventPath(tenant, e.Id)+"/cancel", nil), http.StatusOK)
	if page := decode[oapi.PublicEvent](t, publicEvent(t, api, e.PublicKey)); !page.Cancelled {
		t.Errorf("a cancelled event's page = %+v", page)
	}
	requireError(t, rsvpPublicly(t, api, e.PublicKey, map[string]any{"first_name": "Kim", "email": "kim@example.test", "language": "en"}),
		http.StatusConflict, apierror.Conflict)
	requireStatus(t, confirmRsvp(t, api, http.MethodPost, pm[2]), http.StatusNotFound)
	if got := findPeople(t, api, staff, tenant, "Pat"); len(got) != 0 {
		t.Errorf("added by a link to a cancelled event: %+v", got)
	}
	// A confirmed link still says where things stand.
	requireStatus(t, confirmRsvp(t, api, http.MethodGet, token), http.StatusOK)

	actions := strings.Join(auditActions(t, tenant, admin), "\n")
	if strings.Count(actions, "event_rsvp.confirmed") != 3 || strings.Contains(actions, "lea.tremblay") {
		t.Errorf("audit log = %s", actions)
	}
}

func TestMergingMovesEvents(t *testing.T) {
	api := newAPI(t, auth.Options{})
	tm := newTeam(t, api)
	staff := tm.people["staff"]
	tenant := tm.tenant.Id
	both := addEvent(t, api, staff, tenant, with(eventBody("Both answered", 24*time.Hour), map[string]any{"capacity": 2}))
	only := addEvent(t, api, staff, tenant, eventBody("The duplicate answered", 24*time.Hour))
	keep := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex"})
	dup := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Again"})
	waiting := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Robin"})
	requireStatus(t, addRsvp(t, api, staff, tenant, both.Id, keep.Id, false), http.StatusCreated)
	requireStatus(t, addRsvp(t, api, staff, tenant, both.Id, dup.Id, false), http.StatusCreated)
	requireStatus(t, addRsvp(t, api, staff, tenant, both.Id, waiting.Id, true), http.StatusCreated)
	requireStatus(t, addRsvp(t, api, staff, tenant, only.Id, dup.Id, false), http.StatusCreated)

	requireStatus(t, call(t, api, staff, http.MethodPost, personPath(tenant, keep.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)

	// One answer each, the kept person's; the place freed goes to Robin.
	for _, e := range []oapi.Event{both, only} {
		var live []oapi.EventRsvp
		for _, r := range eventRsvps(t, api, staff, tenant, e.Id) {
			if r.Status == oapi.EventRsvpStatusGoing && r.Person.Id == keep.Id {
				live = append(live, r)
			}
		}
		if len(live) != 1 {
			t.Errorf("%s: the kept person's answers = %+v", e.Id, live)
		}
	}
	if r := rsvpOf(t, eventRsvps(t, api, staff, tenant, both.Id), waiting.Id); r.Status != oapi.EventRsvpStatusGoing {
		t.Errorf("robin = %+v", r)
	}
}
