# 0040: Error reporting

Date: 2026-12-09

Until now an unexpected error was a line in CloudWatch: nobody was told,
and the same fault in ten requests was ten lines. The stack names
Sentry for this. Writ reports panics and the errors behind 500s and
failed jobs to a Sentry-compatible error tracker, without sending
anything personal. Nothing here has run against a real tracker.

## What is reported

- **The API:** a panic (Recover), and the error behind every 500 (a
  handler's unexpected error, authentication or tenant resolution
  failing). A 4xx is the caller's doing and is not reported; neither are
  the expected 503s (a provider not configured, the identity provider's
  keys unavailable).
- **The worker:** a job's panic, and the error of a job that has failed
  for good (its last attempt). An error River will retry is left to the
  retry; a job cancelled on purpose is not reported.
- **The web app:** errors in server components, route handlers, server
  actions and the proxy (Next.js's `onRequestError`), and errors in the
  browser caught by the app's error page or the root `global-error.tsx`.
  An error with a digest happened on the server, which already reported
  it. The root error page shows its words in English and French, written
  into the build from the message files (it has no translations loaded).

## Nothing personal

Each side builds its events from as little as possible, then a scrubber
(`errreport.Scrub` in Go, `scrubEvent` in the web app) runs as
`beforeSend` on every event and removes again anything that could be
personal, whatever the SDK or a later change put there:

- no request body, cookies, query string or fragment (unsubscribe,
  sign-up and invitation tokens travel in them), and no header but
  User-Agent and Content-Type;
- no user but Writ's own UUID: no email, name, username or IP address;
- no breadcrumbs, extra data, threads, logs or local variables;
- **no exception messages.** A message can quote personal data (a
  database error echoing a value, a validation message). An exception
  keeps its type and stack. The Go side keeps a summary known to be safe:
  a PostgreSQL error's SQLSTATE code, a context error, or a message the
  Go runtime wrote;
- tags only from a fixed list: request ID, route pattern (never the raw
  path), status, tenant ID (a UUID) and a job's kind (never its
  arguments).

Tracing, session replay, profiling and logs are off. Tests feed both
scrubbers events full of fictional personal data and check none of it
survives.

## Configuration

- **API and worker:** `SENTRY_DSN` turns reporting on; without it the
  `errreport.Nop` reporter is used and nothing is sent. An invalid DSN
  stops start-up (the error does not quote it). `SENTRY_ENVIRONMENT`
  names the environment, `ENVIRONMENT` otherwise. The release is the git
  commit, stamped by the Dockerfile's `GIT_COMMIT` (the deploy passes
  `github.sha`) or read from Go's build information. Shutdown waits up to
  five seconds for reports in flight.
- **Web:** `SENTRY_DSN` on the server; `NEXT_PUBLIC_SENTRY_DSN` in the
  browser, set at build time. The SDK is imported only when a DSN is set.
  Sentry's build plugin (`withSentryConfig`) is not used, so no source
  maps are uploaded: that would send the code to the tracker's host
  before one is chosen.
- **Terraform:** `sentry_enabled` (off by default and in staging) creates
  the empty `SENTRY_DSN` secret and gives it to the API, the worker and
  the web app. A person sets its value before deploying with it on.

## The host is not chosen

Writ keeps all data in ca-central-1, and sentry.io has no Canadian
region. Even scrubbed, events carry tenant and user IDs, route patterns
and stack traces. The options are self-hosted Sentry or GlitchTip in
ca-central-1, or a hosted service after a privacy review; the code works
with any of them. Listed in docs/before-launch.md.
