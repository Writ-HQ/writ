# 0079: The admin panel, phase 5: error tracking

Date: 2026-12-12

## Why

Error reporting (decision 0040) sends panics, the errors behind 500s,
jobs' final failures and the web app's errors to a Sentry-compatible
tracker, but none is chosen: sentry.io has no Canadian region, and
running Sentry ourselves is about twenty containers, Kafka and
ClickHouse among them. Until then, Writ's team cannot see what went
wrong from Writ itself, and phase 4 (decision 0078) hides jobs' error
text because it can hold what a workspace wrote.

## Decision

- **Writ keeps its own record of errors,** next to Sentry, not instead
  of it: with `SENTRY_DSN` both get each error; without it, Writ's own
  record is the only one. It holds exactly what errreport already
  captures as safe for Sentry: the error's type, its safe summary (such
  as `SQLSTATE 23505`), the stack's functions, files and lines, where
  it happened (route pattern or job kind), the HTTP status, the request
  id, the release, and the ids of the workspace and account. **Never**
  an error's own text, a request, a body or a job's arguments.
- **Grouped by fingerprint** (`error_groups`): a hash of the program
  (api, worker or web), level, type, summary, route, job kind and the
  innermost eight functions of Writ's own code. Lines are left out, so
  an edit elsewhere in a file does not split a group. Each group counts
  every occurrence, and keeps at most 100 an hour in `error_events`, so
  a storm cannot fill the database.
- **Status:** open, resolved or ignored. A resolved error opens again
  when it happens again; an ignored one stays ignored. Platform admins
  change it in one click, no confirmation, recorded in the admin
  activity as `error.resolved`, `error.ignored` or `error.reopened`
  (`target_type: error`, the group's id, and the error's type and
  previous status in `metadata`).
- **How errors get there:**
  - the API and the worker: an `errreport.Reporter` (`errtrack.Store`)
    beside Sentry's. Reporting never waits on the database: occurrences
    go on a queue of 256 that one goroutine writes; when it is full they
    are dropped, counted and logged. Shutting down writes what is
    queued;
  - the web app's server: `onRequestError` sends the error's class
    (never its message), the kind of request, the route's pattern and
    the parsed stack to `POST /v1/error-reports` with
    `Writ-Error-Report-Key` (`ERROR_REPORT_KEY`, at least 32
    characters, shared by the API and the web app). Without the key, or
    with a wrong one, the endpoint is 404 like an unknown path. It
    waits three seconds at most and never throws;
  - **browser errors are not sent here:** an open endpoint for them
    would take anyone's made-up reports. They stay with Sentry, after
    the cookie choice (decision 0072).
- **Storage:** `error_groups` and `error_events` are platform-scoped,
  like `platform_audit_log`: platform admins read them under row-level
  security and may change only a group's status. Every write goes
  through the SECURITY DEFINER function `record_error`; occurrences are
  never changed, and only the purge deletes. `purge retention` removes
  occurrences after 90 days and then groups with none left and not seen
  since.
- **The admin panel:** an Errors tab (`/app/admin/errors`; open errors
  unless the URL says otherwise; filters by status and program) and a
  page per error with its counts, the stack of its latest occurrence
  (Writ's own code in bold), and its latest 50 occurrences with the
  workspace and account they happened for, linked to their pages. The
  overview counts errors new in the last 24 hours and those open.
- **Alert emails:** every 15 minutes, the worker's periodic job
  `errtrack.alert` emails each platform admin (not locked or closed,
  with a verified address) one message, in English and French, listing
  the errors that are new or came back after being resolved since the
  last one: up to ten, then a count, each with its type, safe summary,
  program, route or job kind, count and a link to its page. So a storm
  is one email per 15 minutes at most, an error is told once until it is
  resolved and returns, and an ignored one never is. Never a message, a
  workspace or an account. `take_error_alerts` marks what it returns in
  the job's transaction, which is rolled back when no email could be
  sent, so the next run tries again. Who the admins are comes from
  `platform_admin_ids` (ids only); the job reads each address as that
  person. It runs only where the worker has email (`MAIL_FROM`);
  without it the errors wait, unmarked.
- **Terraform's `error_reports_enabled`** (off by default) creates the
  empty `ERROR_REPORT_KEY` secret and gives it to the API and the web
  app; a person fills it (runbooks/staging.md).

## Consequences

- A made-up report needs the key; with it, the most anyone can do is
  record a made-up error, which a platform admin ignores.
- A group's type and summary are what errreport keeps for Sentry, so
  its scrubbing rules (decision 0040) apply here too: a new kind of safe
  summary is added there, once.
- The web app's server code is minified in production, so some of its
  function names are short. Its files and lines still say where.
- `take_error_alerts` and `platform_admin_ids` can be called by the
  application role, as `record_error` can: the most a caller could do
  is mark errors as told, or learn which account ids are platform
  admins.
- The first run after deploying tells every error already open.
- Not in this phase: browser errors, source maps and performance
  tracing. Sentry stays, unused until `SENTRY_DSN` is set.
