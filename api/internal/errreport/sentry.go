package errreport

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// New returns the Reporter for cfg: Sentry's SDK with a DSN, Nop without.
func New(cfg Config) (Reporter, error) {
	if cfg.DSN == "" {
		return Nop{}, nil
	}
	return newSentry(cfg, nil)
}

// Sentry reports to a Sentry-compatible service through Sentry's SDK.
type Sentry struct {
	client *sentry.Client
}

func newSentry(cfg Config, transport sentry.Transport) (*Sentry, error) {
	client, err := sentry.NewClient(sentry.ClientOptions{
		Dsn:         cfg.DSN,
		Environment: cfg.Environment,
		Release:     cfg.Release,
		// The service, in place of the host's name.
		ServerName: cfg.Service,
		// No tracing, logs or metrics: errors only.
		SampleRate:       1,
		EnableTracing:    false,
		TracesSampleRate: 0,
		// Never attach request data, user details or IP addresses.
		DataCollection: &sentry.DataCollection{
			UserInfo:   sentry.Set(false),
			Cookies:    &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
			HTTPBodies: []sentry.BodyType{},
			HTTPHeaders: &sentry.HeaderCollectionConfig{
				Request:  &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
				Response: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
			},
			QueryParams: &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff},
		},
		BeforeSend: Scrub,
		BeforeSendTransaction: func(*sentry.Event, *sentry.EventHint) *sentry.Event {
			return nil
		},
		BeforeBreadcrumb: func(*sentry.Breadcrumb, *sentry.BreadcrumbHint) *sentry.Breadcrumb {
			return nil
		},
		Transport: transport,
	})
	if err != nil {
		// The parse error can quote the DSN, which holds the project's key.
		return nil, errors.New("SENTRY_DSN: is not a valid DSN")
	}
	return &Sentry{client: client}, nil
}

// Error reports err with only its type, stack and safe summary.
func (s *Sentry) Error(ctx context.Context, err error, tags Tags) {
	if err == nil {
		return
	}
	root := rootCause(err)
	stack := sentry.ExtractStacktrace(err)
	if stack == nil {
		stack = sentry.NewStacktrace()
	}
	event := newEvent(sentry.LevelError, tags)
	event.Exception = []sentry.Exception{{
		Type:       typeName(root),
		Value:      errorSummary(err),
		Stacktrace: stack,
	}}
	s.client.CaptureEvent(event, &sentry.EventHint{Context: ctx, OriginalException: err}, nil)
}

// Panic reports a recovered panic with only its type, stack and safe
// summary.
func (s *Sentry) Panic(ctx context.Context, value any, trace string, tags Tags) {
	stack := parseTrace(trace)
	if stack == nil {
		stack = sentry.NewStacktrace()
	}
	event := newEvent(sentry.LevelFatal, tags)
	handled := false
	event.Exception = []sentry.Exception{{
		Type:       typeName(value),
		Value:      panicSummary(value),
		Stacktrace: stack,
		Mechanism:  &sentry.Mechanism{Type: "panic", Handled: &handled},
	}}
	s.client.CaptureEvent(event, &sentry.EventHint{Context: ctx, RecoveredException: value}, nil)
}

// Flush waits for events in flight.
func (s *Sentry) Flush(timeout time.Duration) bool {
	return s.client.Flush(timeout)
}

func newEvent(level sentry.Level, tags Tags) *sentry.Event {
	event := sentry.NewEvent()
	event.Level = level
	event.Tags = tags.values()
	if tags.Route != "" {
		event.Transaction = tags.Route
	}
	if isUUID(tags.UserID) {
		event.User = sentry.User{ID: tags.UserID}
	}
	return event
}

func (t Tags) values() map[string]string {
	v := map[string]string{}
	if t.RequestID != "" {
		v["request_id"] = t.RequestID
	}
	if t.Route != "" {
		v["route"] = t.Route
	}
	if t.Status != 0 {
		v["status"] = strconv.Itoa(t.Status)
	}
	if isUUID(t.TenantID) {
		v["tenant_id"] = t.TenantID
	}
	if t.JobKind != "" {
		v["job_kind"] = t.JobKind
	}
	return v
}

// rootCause follows a chain of wrapped errors to the innermost: its type
// says the most (*pgconn.PgError rather than *fmt.wrapError).
func rootCause(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}

func typeName(v any) string {
	if v == nil {
		return "nil"
	}
	return reflect.TypeOf(v).String()
}

// errorSummary is the only part of an error's message that is sent:
// text that cannot hold personal data, or "". A PostgreSQL error is
// summed up by its SQLSTATE code (its message and detail can quote the
// row), a context error by its fixed text, a runtime error by the text
// the Go runtime wrote.
func errorSummary(err error) string {
	var pgErr *pgconn.PgError
	var rtErr runtime.Error
	switch {
	case errors.As(err, &pgErr):
		return "SQLSTATE " + pgErr.Code
	case errors.Is(err, context.Canceled):
		return context.Canceled.Error()
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded.Error()
	case errors.As(err, &rtErr):
		return rtErr.Error()
	}
	return ""
}

// panicSummary is errorSummary for a panic's value: anything but an
// error, such as a string, is never sent.
func panicSummary(value any) string {
	if err, ok := value.(error); ok {
		return errorSummary(err)
	}
	return ""
}

// parseTrace turns River's "function\n\tfile:line\n" pairs, innermost
// first, into a Sentry stack, outermost first. It returns nil for "".
func parseTrace(trace string) *sentry.Stacktrace {
	lines := strings.Split(strings.TrimRight(trace, "\n"), "\n")
	var frames []sentry.Frame
	for i := 0; i+1 < len(lines); i += 2 {
		function := strings.TrimSpace(lines[i])
		location := strings.TrimSpace(lines[i+1])
		file, lineNo := location, 0
		if at := strings.LastIndexByte(location, ':'); at > 0 {
			if n, err := strconv.Atoi(location[at+1:]); err == nil {
				file, lineNo = location[:at], n
			}
		}
		if function == "" {
			continue
		}
		frames = append(frames, sentry.NewFrame(runtime.Frame{Function: function, File: file, Line: lineNo}))
	}
	if len(frames) == 0 {
		return nil
	}
	for i, j := 0, len(frames)-1; i < j; i, j = i+1, j-1 {
		frames[i], frames[j] = frames[j], frames[i]
	}
	return &sentry.Stacktrace{Frames: frames}
}

func isUUID(s string) bool {
	if s == "" {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil && len(s) == 36
}
