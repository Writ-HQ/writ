package errreport

import (
	"net/http"
	"strings"

	"github.com/getsentry/sentry-go"
)

// allowedHeaders are the only request headers an event may carry.
var allowedHeaders = map[string]bool{
	"User-Agent":   true,
	"Content-Type": true,
}

// allowedTags are the only tags an event may carry.
var allowedTags = map[string]bool{
	"request_id": true,
	"route":      true,
	"status":     true,
	"tenant_id":  true,
	"job_kind":   true,
}

// allowedContexts describe the machine and the Go runtime; nothing about
// a person.
var allowedContexts = map[string]bool{
	"device":  true,
	"os":      true,
	"runtime": true,
}

// Scrub is the client's BeforeSend: the last step before an event leaves
// the process. Whatever built the event, it removes everything that could
// hold personal data:
//
//   - the request's body, cookies, query string and environment, every
//     header but User-Agent and Content-Type, and the query and fragment
//     of its URL (unsubscribe, sign-up and invitation tokens travel in
//     them);
//   - the user, except an ID that is a UUID (Writ's own), so no email,
//     name, username or IP address;
//   - breadcrumbs, the message, extra contexts, threads, attachments and
//     the local variables of stack frames;
//   - every exception's message, unless it is the summary errorSummary
//     makes of the error the event was made from (an SQLSTATE code, a
//     context error, a runtime error);
//   - tags other than request_id, route, status, tenant_id and job_kind,
//     and a tenant_id that is not a UUID.
func Scrub(event *sentry.Event, hint *sentry.EventHint) *sentry.Event {
	if event == nil {
		return nil
	}
	if r := event.Request; r != nil {
		headers := map[string]string{}
		for k, v := range r.Headers {
			if name := http.CanonicalHeaderKey(k); allowedHeaders[name] {
				headers[name] = v
			}
		}
		event.Request = &sentry.Request{
			URL:     StripURL(r.URL),
			Method:  r.Method,
			Headers: headers,
		}
	}

	var user sentry.User
	if isUUID(event.User.ID) {
		user.ID = event.User.ID
	}
	event.User = user

	event.Breadcrumbs = nil
	event.Message = ""
	event.Threads = nil
	event.Attachments = nil
	event.Logs = nil
	event.Fingerprint = nil
	// A transaction name is a route pattern; anything else, such as a raw
	// path with a query, is dropped.
	if strings.ContainsAny(event.Transaction, "?#@") {
		event.Transaction = ""
	}

	for k := range event.Contexts {
		if !allowedContexts[k] {
			delete(event.Contexts, k)
		}
	}
	for k, v := range event.Tags {
		if !allowedTags[k] || (k == "tenant_id" && !isUUID(v)) || (k == "route" && strings.ContainsAny(v, "?#@")) {
			delete(event.Tags, k)
		}
	}

	allowed := ""
	if hint != nil {
		switch {
		case hint.OriginalException != nil:
			allowed = errorSummary(hint.OriginalException)
		case hint.RecoveredException != nil:
			allowed = panicSummary(hint.RecoveredException)
		}
	}
	for i := range event.Exception {
		if event.Exception[i].Value != allowed {
			event.Exception[i].Value = ""
		}
		// No local variables: the Go SDK records none, but a frame can
		// carry them.
		if st := event.Exception[i].Stacktrace; st != nil {
			for j := range st.Frames {
				st.Frames[j].Vars = nil
			}
		}
	}
	return event
}

// StripURL returns u without its query string and fragment.
func StripURL(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i]
	}
	return u
}
