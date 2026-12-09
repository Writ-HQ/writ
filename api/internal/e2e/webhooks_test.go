package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/oapi"
	"github.com/Writ-HQ/writ/api/internal/webhooks"
)

func testWebhookSealer(t *testing.T) *webhooks.Sealer {
	t.Helper()
	s, err := webhooks.NewSealer(bytes.Repeat([]byte{9}, webhooks.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func webhooksPath(tenantID uuid.UUID) string {
	return "/v1/tenants/" + tenantID.String() + "/webhooks"
}

func webhookPath(tenantID, id uuid.UUID) string {
	return webhooksPath(tenantID) + "/" + id.String()
}

// received is one request an endpoint got.
type received struct {
	header http.Header
	body   []byte
}

// hookReceiver is an endpoint: it keeps what it is sent and answers with
// status.
type hookReceiver struct {
	*httptest.Server
	mu     sync.Mutex
	got    []received
	status atomic.Int32
}

func newHookReceiver(t *testing.T) *hookReceiver {
	t.Helper()
	r := &hookReceiver{}
	r.status.Store(http.StatusNoContent)
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.got = append(r.got, received{header: req.Header.Clone(), body: body})
		r.mu.Unlock()
		w.WriteHeader(int(r.status.Load()))
	}))
	t.Cleanup(r.Close)
	return r
}

// next waits for the n-th request (from 1).
func (r *hookReceiver) next(t *testing.T, n int) received {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		if len(r.got) >= n {
			got := r.got[n-1]
			r.mu.Unlock()
			return got
		}
		r.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the endpoint was not sent request %d", n)
	return received{}
}

func (r *hookReceiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

// verified checks a request's signature with secret and returns its payload.
func verified(t *testing.T, got received, secret string) webhooks.Payload {
	t.Helper()
	id, ts := got.header.Get("webhook-id"), got.header.Get("webhook-timestamp")
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || time.Since(time.Unix(n, 0)).Abs() > time.Minute {
		t.Fatalf("webhook-timestamp = %q", ts)
	}
	want, err := webhooks.Sign(secret, id, n, got.body)
	if err != nil {
		t.Fatal(err)
	}
	if got.header.Get("webhook-signature") != want {
		t.Fatalf("webhook-signature = %q, want %q", got.header.Get("webhook-signature"), want)
	}
	if got.header.Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q", got.header.Get("Content-Type"))
	}
	var p webhooks.Payload
	if err := json.Unmarshal(got.body, &p); err != nil {
		t.Fatal(err)
	}
	if p.ID.String() != id {
		t.Errorf("payload id %s, header %s", p.ID, id)
	}
	return p
}

func addWebhook(t *testing.T, api http.Handler, as person, tenantID uuid.UUID, body map[string]any) oapi.CreatedWebhook {
	t.Helper()
	rec := call(t, api, as, http.MethodPost, webhooksPath(tenantID), body)
	requireStatus(t, rec, http.StatusCreated)
	return decode[oapi.CreatedWebhook](t, rec)
}

func deliveries(t *testing.T, api http.Handler, as person, tenantID, id uuid.UUID) []oapi.WebhookDelivery {
	t.Helper()
	rec := call(t, api, as, http.MethodGet, webhookPath(tenantID, id)+"/deliveries?limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	return decode[oapi.WebhookDeliveryPage](t, rec).Data
}

func TestWebhooks(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	owner, admin, staff := tm.people["owner"], tm.people["admin"], tm.people["staff"]
	tenant := tm.tenant.Id
	sink := newHookReceiver(t)

	// Owners and admins manage endpoints; no one else.
	for _, p := range []person{staff, tm.people["volunteer"]} {
		requireError(t, call(t, api, p, http.MethodGet, webhooksPath(tenant), nil), http.StatusForbidden, apierror.PermissionDenied)
		requireError(t, call(t, api, p, http.MethodPost, webhooksPath(tenant), map[string]any{"url": sink.URL, "events": []string{"person.created"}}),
			http.StatusForbidden, apierror.PermissionDenied)
	}
	for field, body := range map[string]map[string]any{
		"url":         {"url": "ftp://example.test/hook", "events": []string{"person.created"}},
		"events":      {"url": sink.URL, "events": []string{}},
		"description": {"url": sink.URL, "events": []string{"person.created"}, "description": "two\nlines"},
	} {
		rec := call(t, api, admin, http.MethodPost, webhooksPath(tenant), body)
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("a bad %s = %d %s", field, rec.Code, rec.Body)
		}
	}

	hook := addWebhook(t, api, admin, tenant, map[string]any{
		"url": sink.URL + "/hooks", "description": "Newsletter sync",
		"events": []string{"case.closed", "person.created", "person.updated", "consent.changed", "case.opened"},
	})
	if !strings.HasPrefix(hook.Secret, "whsec_") || hook.IncludePersonalData || hook.Status != oapi.CreatedWebhookStatusActive ||
		hook.CreatedBy == nil || hook.CreatedBy.Id != admin.id || len(hook.Events) != 5 || hook.Events[0] != oapi.WebhookEventTypePersonCreated {
		t.Fatalf("added = %+v", hook)
	}
	secret := hook.Secret
	rec := call(t, api, owner, http.MethodGet, webhooksPath(tenant), nil)
	requireStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), secret) || strings.Contains(rec.Body.String(), "whsec_") {
		t.Error("the list shows a secret")
	}

	// A person added: ids only.
	alex := addPerson(t, api, staff, tenant, map[string]any{"first_name": "Alex", "last_name": "Example", "emails": []string{"alex@example.test"}})
	got := sink.next(t, 1)
	p := verified(t, got, secret)
	if p.Type != "person.created" || p.WorkspaceID != tenant || p.Data["person_id"] != alex.Id.String() || p.Person != nil {
		t.Errorf("payload = %+v", p)
	}
	if bytes.Contains(got.body, []byte("Alex")) || bytes.Contains(got.body, []byte("alex@")) {
		t.Errorf("a payload without personal data holds some: %s", got.body)
	}

	// With personal data on, a person event carries the person.
	rec = call(t, api, owner, http.MethodPatch, webhookPath(tenant, hook.Id), map[string]any{"include_personal_data": true})
	requireStatus(t, rec, http.StatusOK)
	requireStatus(t, call(t, api, staff, http.MethodPatch, personPath(tenant, alex.Id), map[string]any{"last_name": "Sample"}), http.StatusOK)
	p = verified(t, sink.next(t, 2), secret)
	if p.Type != "person.updated" || p.Person == nil || p.Person.LastName != "Sample" || p.Person.Id != alex.Id {
		t.Errorf("payload with personal data = %+v", p)
	}

	// Consent: the channel, and the person.
	recordConsent(t, api, staff, tenant, alex.Id, map[string]any{"channel": "email", "status": "opted_out", "source": "phone_call"})
	p = verified(t, sink.next(t, 3), secret)
	if p.Type != "consent.changed" || p.Data["channel"] != "email" || p.Data["person_id"] != alex.Id.String() {
		t.Errorf("consent payload = %+v", p)
	}

	// Cases: ids, never the person, even with personal data on.
	c := openCase(t, api, staff, tenant, map[string]any{"person_id": alex.Id, "summary": "Passport renewal"})
	p = verified(t, sink.next(t, 4), secret)
	if p.Type != "case.opened" || p.Data["case_id"] != c.Id.String() || p.Data["person_id"] != alex.Id.String() || p.Person != nil {
		t.Errorf("case payload = %+v", p)
	}
	changeCase(t, api, staff, tenant, c.Id, map[string]any{"status": "closed"})
	if p = verified(t, sink.next(t, 5), secret); p.Type != "case.closed" {
		t.Errorf("closing sent %s", p.Type)
	}

	// An event no endpoint wants is not sent; deleting a person was not chosen.
	requireStatus(t, call(t, api, owner, http.MethodDelete, personPath(tenant, alex.Id), nil), http.StatusNoContent)

	// The deliveries, newest first, each delivered once.
	list := deliveries(t, api, admin, tenant, hook.Id)
	if len(list) != 5 || list[0].EventType != "case.closed" || list[4].EventType != "person.created" {
		t.Fatalf("deliveries = %+v", list)
	}
	for _, d := range list {
		if d.Status != oapi.WebhookDeliveryStatusSucceeded || d.Attempts != 1 || d.ResponseStatus == nil || *d.ResponseStatus != 204 || d.DeliveredAt == nil {
			t.Errorf("delivery = %+v", d)
		}
	}

	// Paused, it is sent nothing but a test; a new secret signs from now on.
	rec = call(t, api, admin, http.MethodPatch, webhookPath(tenant, hook.Id), map[string]any{"paused": true})
	requireStatus(t, rec, http.StatusOK)
	if decode[oapi.Webhook](t, rec).Status != oapi.WebhookStatusPaused {
		t.Error("not paused")
	}
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Sam"})
	rec = call(t, api, admin, http.MethodPost, webhookPath(tenant, hook.Id)+"/secret", nil)
	requireStatus(t, rec, http.StatusOK)
	newSecret := decode[oapi.WebhookSecret](t, rec).Secret
	if newSecret == secret || !strings.HasPrefix(newSecret, "whsec_") {
		t.Fatal("the secret did not change")
	}
	rec = call(t, api, admin, http.MethodPost, webhookPath(tenant, hook.Id)+"/test", nil)
	requireStatus(t, rec, http.StatusAccepted)
	p = verified(t, sink.next(t, 6), newSecret)
	if p.Type != "webhook.test" || len(p.Data) != 0 || p.Person != nil {
		t.Errorf("test payload = %+v", p)
	}
	time.Sleep(300 * time.Millisecond)
	if n := sink.count(); n != 6 {
		t.Errorf("a paused endpoint was sent %d requests, want 6", n)
	}

	// An endpoint that fails is tried again later, and says why.
	failing := newHookReceiver(t)
	failing.status.Store(http.StatusInternalServerError)
	broken := addWebhook(t, api, owner, tenant, map[string]any{"url": failing.URL, "events": []string{"person.created"}})
	addPerson(t, api, staff, tenant, map[string]any{"first_name": "Jo"})
	failing.next(t, 1)
	var d oapi.WebhookDelivery
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if list := deliveries(t, api, owner, tenant, broken.Id); len(list) == 1 && list[0].Attempts == 1 {
			d = list[0]
			break
		}
	}
	if d.Status != oapi.WebhookDeliveryStatusPending || d.ResponseStatus == nil || *d.ResponseStatus != 500 || d.DeliveredAt != nil {
		t.Errorf("a failed attempt = %+v", d)
	}

	// Another workspace sees none of it.
	other := createTenantOfKind(t, api, owner, "Example Group", oapi.TenantKindAdvocacy)
	requireError(t, call(t, api, owner, http.MethodGet, webhookPath(other.Id, hook.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, owner, http.MethodGet, webhookPath(other.Id, hook.Id)+"/deliveries", nil), http.StatusNotFound, apierror.NotFound)

	// Removed, it is gone, and its retries stop.
	requireStatus(t, call(t, api, owner, http.MethodDelete, webhookPath(tenant, broken.Id), nil), http.StatusNoContent)
	requireError(t, call(t, api, owner, http.MethodGet, webhookPath(tenant, broken.Id), nil), http.StatusNotFound, apierror.NotFound)
	requireError(t, call(t, api, owner, http.MethodDelete, webhookPath(tenant, broken.Id), nil), http.StatusNotFound, apierror.NotFound)

	// Every change is in the audit log, without the secret or the address.
	rec = call(t, api, owner, http.MethodGet, "/v1/tenants/"+tenant.String()+"/audit-events?entity_type=webhook&limit=100", nil)
	requireStatus(t, rec, http.StatusOK)
	actions := map[string]int{}
	for _, e := range decode[oapi.AuditEventPage](t, rec).Data {
		actions[e.Action]++
	}
	if actions["webhook.created"] != 2 || actions["webhook.updated"] != 2 || actions["webhook.secret_rotated"] != 1 || actions["webhook.deleted"] != 1 {
		t.Errorf("audit = %v", actions)
	}
	if strings.Contains(rec.Body.String(), "whsec_") || strings.Contains(rec.Body.String(), sink.URL) {
		t.Error("the audit log holds a secret or an address")
	}
}

func TestWebhookSignupAndLimit(t *testing.T) {
	api := newAPI(t, auth.Options{})
	startWorker(t)
	tm := newTeam(t, api)
	owner := tm.people["owner"]
	tenant := tm.tenant.Id
	sink := newHookReceiver(t)

	addWebhook(t, api, owner, tenant, map[string]any{"url": sink.URL, "events": []string{"person.merged", "person.restored"}})
	for i := 1; i < webhooks.MaxEndpoints; i++ {
		addWebhook(t, api, owner, tenant, map[string]any{"url": sink.URL + "/" + strconv.Itoa(i), "events": []string{"case.updated"}})
	}
	requireError(t, call(t, api, owner, http.MethodPost, webhooksPath(tenant), map[string]any{"url": sink.URL, "events": []string{"case.updated"}}),
		http.StatusConflict, apierror.TooManyWebhooks)

	// Paging walks all ten.
	var seen int
	q := "?limit=4"
	for range 5 {
		rec := call(t, api, owner, http.MethodGet, webhooksPath(tenant)+q, nil)
		requireStatus(t, rec, http.StatusOK)
		page := decode[oapi.WebhookPage](t, rec)
		seen += len(page.Data)
		if page.Page.NextCursor == nil {
			break
		}
		q = "?limit=4&cursor=" + *page.Page.NextCursor
	}
	if seen != webhooks.MaxEndpoints {
		t.Errorf("paged through %d endpoints", seen)
	}

	// A merge names both people.
	kept := addPerson(t, api, owner, tenant, map[string]any{"first_name": "Robin", "emails": []string{"robin@example.test"}})
	dup := addPerson(t, api, owner, tenant, map[string]any{"first_name": "Robin", "emails": []string{"robin@example.test"}})
	requireStatus(t, call(t, api, owner, http.MethodPost, personPath(tenant, kept.Id)+"/merge", map[string]any{"duplicate_id": dup.Id}), http.StatusOK)
	got := sink.next(t, 1)
	var p webhooks.Payload
	if err := json.Unmarshal(got.body, &p); err != nil {
		t.Fatal(err)
	}
	if p.Type != "person.merged" || p.Data["person_id"] != kept.Id.String() || p.Data["merged_person_id"] != dup.Id.String() {
		t.Errorf("merge payload = %+v", p)
	}
}
