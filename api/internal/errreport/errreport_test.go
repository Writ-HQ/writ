package errreport

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/jackc/pgx/v5/pgconn"
)

// Fictional values that must never leave the process.
const (
	email      = "jane.doe@example.ca"
	name       = "Jane Doe"
	token      = "tok_9f8e7d6c5b4a"                   //nolint:gosec // fictional
	bearer     = "Bearer eyJhbGciOiJSUzI1NiJ9.secret" //nolint:gosec // fictional
	cookie     = "writ-session=c0ok1eVa1ue"
	body       = `{"email":"jane.doe@example.ca","note":"lives at 12 Elm St"}`
	clientIP   = "203.0.113.9"
	tenantUUID = "6f1f8d2a-1b2c-4d3e-8f90-a1b2c3d4e5f6"
	userUUID   = "0b9e3c1d-2a4f-4b6c-9d8e-7f6a5b4c3d2e"
	testDSN    = "https://publickey@errors.example.invalid/1"
)

var forbidden = []string{email, name, token, bearer, "eyJhbGciOiJSUzI1NiJ9", "c0ok1eVa1ue", "12 Elm St", clientIP, "fragment-secret"}

func assertClean(t *testing.T, event *sentry.Event) string {
	t.Helper()
	b, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshalling the event: %v", err)
	}
	out := string(b)
	for _, s := range forbidden {
		if strings.Contains(out, s) {
			t.Errorf("event still contains %q:\n%s", s, out)
		}
	}
	return out
}

// dirtyEvent holds personal data everywhere an event can.
func dirtyEvent() *sentry.Event {
	event := sentry.NewEvent()
	event.Message = "could not save " + email
	event.Transaction = "/v1/unsubscribe?token=" + token
	event.Request = &sentry.Request{
		URL:         "https://api.example.ca/v1/unsubscribe?token=" + token + "#fragment-secret",
		Method:      "POST",
		Data:        body,
		QueryString: "token=" + token,
		Cookies:     cookie,
		Headers: map[string]string{
			"Authorization":   bearer,
			"Cookie":          cookie,
			"X-Forwarded-For": clientIP,
			"user-agent":      "Mozilla/5.0 (test)",
			"Content-Type":    "application/json",
		},
		Env: map[string]string{"REMOTE_ADDR": clientIP},
	}
	event.User = sentry.User{ID: email, Email: email, IPAddress: clientIP, Username: name, Name: name,
		Data: map[string]string{"phone": "+16135550123"}}
	event.Breadcrumbs = []*sentry.Breadcrumb{
		{Type: "http", Category: "http", Data: map[string]any{"url": "https://api.example.ca/v1/signup/confirm?token=" + token}},
		{Category: "console", Message: "saving " + email},
	}
	event.Tags = map[string]string{"email": email, "tenant_id": name, "route": "/v1/people", "request_id": "req-1"}
	event.Contexts = map[string]sentry.Context{
		"person":  {"email": email},
		"runtime": {"name": "go"},
	}
	event.Exception = []sentry.Exception{{
		Type:  "*errors.errorString",
		Value: "duplicate " + email,
		Stacktrace: &sentry.Stacktrace{Frames: []sentry.Frame{{
			Function: "save", Vars: map[string]any{"addr": email},
		}}},
	}}
	return event
}

func TestScrubRemovesPersonalData(t *testing.T) {
	event := Scrub(dirtyEvent(), &sentry.EventHint{OriginalException: errors.New("duplicate " + email)})
	out := assertClean(t, event)

	if event.Request.URL != "https://api.example.ca/v1/unsubscribe" || event.Request.Method != "POST" {
		t.Errorf("request = %+v, want the URL without query or fragment, and the method", event.Request)
	}
	if len(event.Request.Headers) != 2 || event.Request.Headers["User-Agent"] == "" || event.Request.Headers["Content-Type"] == "" {
		t.Errorf("headers = %v, want User-Agent and Content-Type only", event.Request.Headers)
	}
	if event.Request.Data != "" || event.Request.Cookies != "" || event.Request.QueryString != "" || event.Request.Env != nil {
		t.Errorf("request kept a body, cookies, query or env: %+v", event.Request)
	}
	if !event.User.IsEmpty() {
		t.Errorf("user = %+v, want empty: its ID is not a UUID", event.User)
	}
	if len(event.Breadcrumbs) != 0 || event.Message != "" || event.Transaction != "" {
		t.Errorf("breadcrumbs, message or transaction kept: %s", out)
	}
	if len(event.Tags) != 2 || event.Tags["route"] != "/v1/people" || event.Tags["request_id"] != "req-1" {
		t.Errorf("tags = %v, want route and request_id only", event.Tags)
	}
	if _, ok := event.Contexts["person"]; ok || event.Contexts["runtime"] == nil {
		t.Errorf("contexts = %v, want runtime only", event.Contexts)
	}
	if event.Exception[0].Value != "" || event.Exception[0].Type != "*errors.errorString" {
		t.Errorf("exception = %+v, want its type without its message", event.Exception[0])
	}
}

func TestScrubKeepsAUUIDUserAndSafeSummary(t *testing.T) {
	event := sentry.NewEvent()
	event.User = sentry.User{ID: userUUID, Email: email, IPAddress: clientIP}
	event.Tags = map[string]string{"tenant_id": tenantUUID}
	err := &pgconn.PgError{Code: "23505"}
	event.Exception = []sentry.Exception{{Value: "SQLSTATE 23505"}, {Value: "SQLSTATE 23505 " + email}}

	event = Scrub(event, &sentry.EventHint{OriginalException: err})
	assertClean(t, event)
	if !reflect.DeepEqual(event.User, sentry.User{ID: userUUID}) {
		t.Errorf("user = %+v, want only the ID", event.User)
	}
	if event.Tags["tenant_id"] != tenantUUID {
		t.Errorf("tags = %v, want tenant_id kept", event.Tags)
	}
	if event.Exception[0].Value != "SQLSTATE 23505" || event.Exception[1].Value != "" {
		t.Errorf("exceptions = %+v, want only the summary kept", event.Exception)
	}
}

func TestStripURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://app.example.ca/en/invite#" + token:       "https://app.example.ca/en/invite",
		"/v1/signup/confirm?token=" + token:               "/v1/signup/confirm",
		"https://app.example.ca/fr/forms/abc?x=1#y":       "https://app.example.ca/fr/forms/abc",
		"https://api.example.ca/v1/tenants/" + tenantUUID: "https://api.example.ca/v1/tenants/" + tenantUUID,
	} {
		if got := StripURL(in); got != want {
			t.Errorf("StripURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func newTestSentry(t *testing.T) (*Sentry, *sentry.MockTransport) {
	t.Helper()
	transport := &sentry.MockTransport{}
	s, err := newSentry(Config{DSN: testDSN, Environment: "test", Release: "abc123", Service: "api"}, transport)
	if err != nil {
		t.Fatalf("newSentry() error = %v", err)
	}
	return s, transport
}

func onlyEvent(t *testing.T, transport *sentry.MockTransport) *sentry.Event {
	t.Helper()
	events := transport.Events()
	if len(events) != 1 {
		t.Fatalf("sent %d events, want 1", len(events))
	}
	return events[0]
}

func TestErrorSendsTypeStackAndTagsOnly(t *testing.T) {
	s, transport := newTestSentry(t)
	pgErr := &pgconn.PgError{Code: "23505", Message: "duplicate key value", Detail: "Key (email)=(" + email + ") already exists."}
	err := fmt.Errorf("saving %s for %s: %w", email, name, pgErr)

	s.Error(t.Context(), err, Tags{
		RequestID: "req-42", Route: "/v1/tenants/{tenant_id}/people", Status: 500,
		TenantID: tenantUUID, UserID: userUUID,
	})
	s.Flush(0)

	event := onlyEvent(t, transport)
	out := assertClean(t, event)
	if strings.Contains(out, "duplicate key") {
		t.Errorf("event carries the database's message: %s", out)
	}
	ex := event.Exception[0]
	if ex.Type != "*pgconn.PgError" || ex.Value != "SQLSTATE 23505" || ex.Stacktrace == nil || len(ex.Stacktrace.Frames) == 0 {
		t.Errorf("exception = %+v, want the root type, the SQLSTATE and a stack", ex)
	}
	want := map[string]string{"request_id": "req-42", "route": "/v1/tenants/{tenant_id}/people", "status": "500", "tenant_id": tenantUUID}
	for k, v := range want {
		if event.Tags[k] != v {
			t.Errorf("tag %s = %q, want %q", k, event.Tags[k], v)
		}
	}
	if !reflect.DeepEqual(event.User, sentry.User{ID: userUUID}) {
		t.Errorf("user = %+v, want only Writ's ID", event.User)
	}
	if event.ServerName != "api" || event.Environment != "test" || event.Release != "abc123" {
		t.Errorf("server, environment, release = %q, %q, %q", event.ServerName, event.Environment, event.Release)
	}
}

func TestPanicSendsNoMessageUnlessTheRuntimeWroteIt(t *testing.T) {
	s, transport := newTestSentry(t)
	s.Panic(t.Context(), "cannot email "+email, "", Tags{JobKind: "mail_send"})
	event := onlyEvent(t, transport)
	assertClean(t, event)
	if ex := event.Exception[0]; ex.Type != "string" || ex.Value != "" || ex.Mechanism == nil || ex.Mechanism.Type != "panic" {
		t.Errorf("exception = %+v, want the type only, as a panic", ex)
	}
	if event.Tags["job_kind"] != "mail_send" || event.Level != sentry.LevelFatal {
		t.Errorf("tags = %v, level = %q", event.Tags, event.Level)
	}

	s, transport = newTestSentry(t)
	var rtErr error
	func() {
		defer func() { rtErr, _ = recover().(error) }()
		var empty []int
		_ = empty[len(threeBytes())] //nolint:gosec // the panic is the point
	}()
	s.Panic(t.Context(), rtErr, "", Tags{})
	if ex := onlyEvent(t, transport).Exception[0]; ex.Value != "runtime error: index out of range [3] with length 0" {
		t.Errorf("exception = %+v, want the runtime's message", ex)
	}
}

func TestPanicUsesRiversTrace(t *testing.T) {
	s, transport := newTestSentry(t)
	trace := "github.com/Writ-HQ/writ/api/internal/messaging.(*SendWorker).Work\n\t/src/internal/messaging/send.go:42\n" +
		"github.com/riverqueue/river.(*wrapperWorkUnit).Work\n\t/go/river/work_unit.go:10\n"
	s.Panic(t.Context(), errors.New("x"), trace, Tags{JobKind: "mail_send"})
	frames := onlyEvent(t, transport).Exception[0].Stacktrace.Frames
	if len(frames) != 2 || frames[1].Lineno != 42 || !strings.HasSuffix(frames[1].Function, "Work") || frames[0].Lineno != 10 {
		t.Errorf("frames = %+v, want River's two, outermost first", frames)
	}
}

func TestNew(t *testing.T) {
	if r, err := New(Config{}); err != nil || r != (Nop{}) {
		t.Errorf("New() without a DSN = %v, %v; want Nop", r, err)
	}
	_, err := New(Config{DSN: "not a dsn secretkey"})
	if err == nil || strings.Contains(err.Error(), "secretkey") {
		t.Errorf("New() with a bad DSN error = %v, want one that does not quote it", err)
	}
	if r, err := New(Config{DSN: testDSN}); err != nil {
		t.Errorf("New() = %v, %v", r, err)
	}
}

func TestLoadConfig(t *testing.T) {
	env := map[string]string{"SENTRY_DSN": " " + testDSN + " "}
	cfg := LoadConfig(func(k string) string { return env[k] }, "worker", "staging")
	if cfg.DSN != testDSN || cfg.Environment != "staging" || cfg.Service != "worker" {
		t.Errorf("cfg = %+v", cfg)
	}
	env["SENTRY_ENVIRONMENT"] = "production"
	if cfg := LoadConfig(func(k string) string { return env[k] }, "api", "staging"); cfg.Environment != "production" {
		t.Errorf("environment = %q, want SENTRY_ENVIRONMENT's", cfg.Environment)
	}
}

// threeBytes returns three bytes, which the compiler cannot see through, so an
// index with it panics at run time.
func threeBytes() []byte { return []byte("abc") }
