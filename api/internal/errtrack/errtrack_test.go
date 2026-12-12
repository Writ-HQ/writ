package errtrack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/oapi"
)

// fakeDB answers record_error with a group id and keeps what it was given.
// While gate is not nil, each write waits for it.
type fakeDB struct {
	mu    sync.Mutex
	calls [][]any
	gate  chan struct{}
	err   error
}

func (d *fakeDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("not used")
}

func (d *fakeDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("not used")
}

func (d *fakeDB) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if d.gate != nil {
		<-d.gate
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, args)
	return row{err: d.err}
}

func (d *fakeDB) recorded() [][]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([][]any(nil), d.calls...)
}

type row struct{ err error }

func (r row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*uuid.UUID) = uuid.New()
	return nil
}

func occurrence() Occurrence {
	return Occurrence{
		Service: ServiceAPI,
		Captured: errreport.Captured{Level: errreport.LevelError, Type: "*pgconn.PgError", Summary: "SQLSTATE 23505", Frames: []errreport.Frame{
			{Function: "net/http.(*conn).serve", File: "server.go", Line: 2000},
			{Function: "github.com/Writ-HQ/writ/api/internal/contacts.(*Handler).CreatePerson", File: "handler.go", Line: 120, InApp: true},
			{Function: "github.com/Writ-HQ/writ/api/internal/contacts.(*Service).Create", File: "service.go", Line: 80, InApp: true},
		}},
		Route: "POST /v1/tenants/{tenant_id}/people",
	}
}

func TestFingerprint(t *testing.T) {
	base := occurrence()
	fp := base.Fingerprint()
	if len(fp) != 32 {
		t.Fatalf("fingerprint is %d bytes, want 32", len(fp))
	}

	same := occurrence()
	same.Captured.Frames[2].Line = 95                   // an edit elsewhere in the file
	same.Captured.Frames[0].Function = "net/http.other" // not Writ's code
	same.TenantID, same.UserID, same.RequestID, same.Status = uuid.New(), uuid.New(), "req", 500
	if !bytes.Equal(same.Fingerprint(), fp) {
		t.Error("lines, other code and the request split a group")
	}

	for name, change := range map[string]func(*Occurrence){
		"service":  func(o *Occurrence) { o.Service = ServiceWorker },
		"level":    func(o *Occurrence) { o.Captured.Level = errreport.LevelPanic },
		"type":     func(o *Occurrence) { o.Captured.Type = "*errors.errorString" },
		"summary":  func(o *Occurrence) { o.Captured.Summary = "SQLSTATE 23503" },
		"route":    func(o *Occurrence) { o.Route = "PATCH /v1/tenants/{tenant_id}/people/{person_id}" },
		"job kind": func(o *Occurrence) { o.JobKind = "mailing.send" },
		"function": func(o *Occurrence) { o.Captured.Frames[2].Function += "Many" },
	} {
		o := occurrence()
		change(&o)
		if bytes.Equal(o.Fingerprint(), fp) {
			t.Errorf("a different %s made the same group", name)
		}
	}

	// Fields cannot run into each other.
	a, b := occurrence(), occurrence()
	a.Route, a.JobKind = "ab", ""
	b.Route, b.JobKind = "a", "b"
	if bytes.Equal(a.Fingerprint(), b.Fingerprint()) {
		t.Error("route and job kind run together")
	}
}

func TestRecordClipsAndChecks(t *testing.T) {
	ctx := t.Context()
	db := &fakeDB{}
	if _, err := Record(ctx, db, Occurrence{Service: "mobile", Captured: errreport.Captured{Level: errreport.LevelError}}); err == nil {
		t.Error("an unknown service was recorded")
	}
	if _, err := Record(ctx, db, Occurrence{Service: ServiceAPI, Captured: errreport.Captured{Level: "warning"}}); err == nil {
		t.Error("an unknown level was recorded")
	}
	if len(db.recorded()) != 0 {
		t.Fatal("a refused occurrence reached the database")
	}

	o := occurrence()
	o.Captured.Type = ""
	o.Route = strings.Repeat("é", 400)
	o.Status = 42
	for i := range 60 {
		o.Captured.Frames = append(o.Captured.Frames, errreport.Frame{Function: "f", File: "x.go", Line: i - 5})
	}
	if _, err := Record(ctx, db, o); err != nil {
		t.Fatal(err)
	}
	args := db.recorded()[0]
	if args[3] != "unknown" {
		t.Errorf("type = %v, want unknown", args[3])
	}
	if n := len([]rune(args[5].(string))); n != maxRoute {
		t.Errorf("route has %d characters, want %d", n, maxRoute)
	}
	var frames []errreport.Frame
	if err := json.Unmarshal(args[13].(json.RawMessage), &frames); err != nil {
		t.Fatal(err)
	}
	if len(frames) != 50 || frames[len(frames)-1].Line != 54 {
		t.Errorf("%d frames ending at line %d, want the innermost 50", len(frames), frames[len(frames)-1].Line)
	}
	for _, f := range frames {
		if f.Line < 0 {
			t.Errorf("a negative line was kept: %+v", f)
		}
	}
	if status := args[10].(pgtype.Int4); status.Valid {
		t.Errorf("status = %v, want none for 42", status)
	}

	db.err = errors.New("down")
	if _, err := Record(ctx, db, occurrence()); err == nil {
		t.Error("a failed write was not returned")
	}
}

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestStoreQueuesAndDrops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := &fakeDB{gate: make(chan struct{})}
	s := NewStore(ctx, db, ServiceAPI, "v1", "test", quiet())

	tenant := uuid.New()
	tags := errreport.Tags{Route: "GET /v1/me", Status: 500, TenantID: tenant.String(), UserID: "not-a-uuid", RequestID: "req-1"}
	// One is taken off the queue and waits on the database; the queue
	// holds queueSize more; the rest are dropped.
	const extra = 10
	for range queueSize + 1 + extra {
		s.Error(ctx, errors.New("boom"), tags)
	}
	s.Error(ctx, nil, tags) // nothing to report
	if d := s.Dropped(); d < extra {
		t.Errorf("dropped %d, want at least %d", d, extra)
	}
	if s.Flush(20 * time.Millisecond) {
		t.Error("Flush said done while writes wait")
	}

	close(db.gate)
	if !s.Flush(5 * time.Second) {
		t.Fatal("the queue was not written")
	}
	calls := db.recorded()
	if want := queueSize + 1 + extra - int(s.Dropped()); len(calls) != want {
		t.Errorf("%d written, want %d", len(calls), want)
	}
	first := calls[0]
	if first[1] != ServiceAPI || first[7] != "v1" || first[8] != "test" || first[9] != "req-1" {
		t.Errorf("written = %v", first)
	}
	if got := first[11].(uuid.NullUUID); !got.Valid || got.UUID != tenant {
		t.Errorf("tenant = %v, want %v", got, tenant)
	}
	if got := first[12].(uuid.NullUUID); got.Valid {
		t.Errorf("an account id that is not a UUID was kept: %v", got)
	}
}

func TestStorePanics(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db := &fakeDB{}
	s := NewStore(ctx, db, ServiceWorker, "", "", quiet())
	s.Panic(ctx, "index out of range", "goroutine 1 [running]:\n", errreport.Tags{JobKind: "export.write"})
	if !s.Flush(5 * time.Second) {
		t.Fatal("not written")
	}
	args := db.recorded()[0]
	if args[1] != ServiceWorker || args[2] != errreport.LevelPanic || args[6] != "export.write" {
		t.Errorf("written = %v", args)
	}
}

func TestStoreWritesWhatIsQueuedOnShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	db := &fakeDB{gate: make(chan struct{})}
	s := NewStore(ctx, db, ServiceAPI, "", "", quiet())
	for range 5 {
		s.Error(ctx, errors.New("boom"), errreport.Tags{})
	}
	cancel()
	close(db.gate)
	if !s.Flush(5 * time.Second) {
		t.Fatal("what was queued was not written")
	}
	if n := len(db.recorded()); n != 5 {
		t.Errorf("%d written, want 5", n)
	}
}

const testKey = "a-test-key-that-is-long-enough-for-the-intake"

func report() *oapi.ErrorReport {
	inApp := true
	release := "web-1"
	return &oapi.ErrorReport{
		Type: "TypeError", Kind: oapi.Render, Route: "/[locale]/app/contacts", Release: &release,
		Frames: []oapi.ErrorFrame{{Function: "ContactsPage", File: "app/[locale]/app/contacts/page.tsx", Line: 12, InApp: &inApp}},
	}
}

func TestHandler(t *testing.T) {
	ctx := t.Context()
	send := func(h *Handler, key string, body *oapi.ErrorReport) oapi.CreateErrorReportResponseObject {
		t.Helper()
		res, err := h.CreateErrorReport(ctx, oapi.CreateErrorReportRequestObject{
			Params: oapi.CreateErrorReportParams{WritErrorReportKey: &key}, Body: body,
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	t.Run("without the key it is not there", func(t *testing.T) {
		db := &fakeDB{}
		for name, h := range map[string]*Handler{
			"no key":    NewHandler(db, "", "test"),
			"short key": NewHandler(db, "short", "test"),
			"nil":       nil,
		} {
			for _, key := range []string{"", "short", testKey} {
				if _, ok := send(h, key, report()).(oapi.CreateErrorReport404JSONResponse); !ok {
					t.Errorf("%s, key %q: not 404", name, key)
				}
			}
		}
		h := NewHandler(db, testKey, "test")
		for _, key := range []string{"", testKey + "x", strings.ToUpper(testKey)} {
			if _, ok := send(h, key, report()).(oapi.CreateErrorReport404JSONResponse); !ok {
				t.Errorf("key %q: not 404", key)
			}
		}
		if len(db.recorded()) != 0 {
			t.Error("a report without the key was recorded")
		}
	})

	t.Run("a report is checked", func(t *testing.T) {
		db := &fakeDB{}
		h := NewHandler(db, testKey, "test")
		if _, ok := send(h, testKey, nil).(oapi.CreateErrorReport400JSONResponse); !ok {
			t.Error("no body: not 400")
		}
		for name, change := range map[string]func(*oapi.ErrorReport){
			"no type":      func(r *oapi.ErrorReport) { r.Type = "" },
			"long type":    func(r *oapi.ErrorReport) { r.Type = strings.Repeat("x", 201) },
			"kind":         func(r *oapi.ErrorReport) { r.Kind = "browser" },
			"route":        func(r *oapi.ErrorReport) { r.Route = strings.Repeat("x", 301) },
			"release":      func(r *oapi.ErrorReport) { s := strings.Repeat("x", 101); r.Release = &s },
			"frames":       func(r *oapi.ErrorReport) { r.Frames = make([]oapi.ErrorFrame, 51) },
			"line":         func(r *oapi.ErrorReport) { r.Frames[0].Line = -1 },
			"frame's file": func(r *oapi.ErrorReport) { r.Frames[0].File = strings.Repeat("x", 301) },
		} {
			r := report()
			change(r)
			if _, ok := send(h, testKey, r).(oapi.CreateErrorReport422JSONResponse); !ok {
				t.Errorf("%s: not 422", name)
			}
		}
		if len(db.recorded()) != 0 {
			t.Error("a report that is not valid was recorded")
		}
	})

	t.Run("a good report is kept as the web app's", func(t *testing.T) {
		db := &fakeDB{}
		h := NewHandler(db, testKey, "staging")
		if _, ok := send(h, testKey, report()).(oapi.CreateErrorReport204Response); !ok {
			t.Fatal("not 204")
		}
		args := db.recorded()[0]
		if args[1] != ServiceWeb || args[2] != errreport.LevelError || args[3] != "TypeError" || args[4] != "render" ||
			args[5] != "/[locale]/app/contacts" || args[7] != "web-1" || args[8] != "staging" {
			t.Errorf("written = %v", args)
		}
		if got := args[11].(uuid.NullUUID); got.Valid {
			t.Error("the web app's report named a workspace")
		}
	})
}
