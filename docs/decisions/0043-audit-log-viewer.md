# 0043: The audit log, for owners

Date: 2026-12-09

Writ has recorded sensitive actions in `audit_log` from the start
(decision 0002), but no one could read it without a database. An office
answering a privacy complaint, or an owner wondering who exported the
contacts, needs to see it.

## What it does

- **`GET /v1/tenants/{tenant_id}/audit-events`**: the workspace's events,
  newest first, 50 a page (at most 100), with cursor paging. Filters:
  `actor_id` (who), `entity_type` (what kind of thing) and `entity_id`
  (one thing). Each event has its action (`entity.verb`), what it
  happened to by type and id, who did it (a teammate, or null for Writ
  itself: jobs and webhooks) and its metadata, which by the audit
  module's own rule never holds personal data.
- **Owners only**, through a new permission, `audit.read`. Admins do not
  get it: the log shows what admins did, and an owner is the one who
  answers for the workspace. The permission table test and the web app's
  copy of it change with it.
- **Package `auditlog`** serves it. It owns no tables: it reads through
  `audit.List` inside `database.WithTenant`, so row-level security keeps
  each workspace to its own events, and names people through
  `auth.People`. (`audit` cannot check permissions itself: `tenants`
  records audit events, so `audit` must not import it.)
- **Web: Settings → Activity log** (`/app/settings/activity`), for owners.
  Each action the API records is worded in English and French ("Example
  Admin deleted a person"); one the web app does not know yet shows as
  its name. A test reads the Go code and fails if an action recorded by
  name is not worded. Events about a person, a case or a conversation link
  to it. Filters and the cursor are in the URL, ids only.
- Reading the log is not itself recorded: it changes nothing, and
  recording every read would fill the log with itself.

## Not done

- No export of the log, and no date range filter; ask when an office
  needs one.
- Security events (sign-ups, disabled accounts) are per user, not per
  workspace, and are not shown here.
