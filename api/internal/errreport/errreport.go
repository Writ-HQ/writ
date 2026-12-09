// Package errreport sends unexpected errors and panics to an error
// tracker (decision 0040). Sentry's SDK sits behind the Reporter
// interface; with no SENTRY_DSN nothing is sent and Nop is used.
//
// Nothing personal is ever sent. An error's message can quote personal
// data (a database error echoing a value, a wrapped validation message),
// so only its type, its stack and a summary known to be safe leave the
// process: a PostgreSQL error's SQLSTATE code, a context error, or a
// message the Go runtime wrote. Requests, headers, cookies, bodies, query
// strings, breadcrumbs and the user's details are never attached; Scrub
// removes them again from every event before it is sent, in case a
// future change or the SDK adds them.
package errreport

import (
	"context"
	"time"
)

// Tags are what an event may say about where it happened. Nothing else
// is attached.
type Tags struct {
	// RequestID is the API request's ID (X-Request-ID).
	RequestID string
	// Route is the matched route pattern, such as
	// /v1/tenants/{tenant_id}/people/{person_id}; never the raw path.
	Route string
	// Status is the HTTP status the API answered with.
	Status int
	// TenantID and UserID are Writ's UUIDs. Anything that is not a UUID
	// is dropped.
	TenantID string
	UserID   string
	// JobKind is a River job's kind, such as mail_send; never its
	// arguments.
	JobKind string
}

// Reporter reports what should never happen: errors that became a 5xx
// response or failed a job for good, and panics.
type Reporter interface {
	// Error reports an unexpected error.
	Error(ctx context.Context, err error, tags Tags)
	// Panic reports a recovered panic. trace is the panicking goroutine's
	// stack as "function\n\tfile:line\n" pairs, as River gives it; empty
	// means the stack where Panic is called, which inside a deferred
	// recover still holds the panicking frames.
	Panic(ctx context.Context, value any, trace string, tags Tags)
	// Flush waits up to timeout for events in flight to be sent, and
	// says whether they all were.
	Flush(timeout time.Duration) bool
}

// Nop reports nothing. It is what runs without SENTRY_DSN, and in tests.
type Nop struct{}

// Error does nothing.
func (Nop) Error(context.Context, error, Tags) {}

// Panic does nothing.
func (Nop) Panic(context.Context, any, string, Tags) {}

// Flush has nothing to wait for.
func (Nop) Flush(time.Duration) bool { return true }
