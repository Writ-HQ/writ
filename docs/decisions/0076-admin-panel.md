# 0076: The admin panel, phase 1

Date: 2026-12-12

## Why

Platform admins (users.platform_admin, set only by an operator) could
lock accounts, set a workspace's billing and review large first
mailings. Two of those had no screen. Their actions went only into the
affected workspace's audit log or the account's security events, so no
one record showed what Writ's own team had done. The admin panel is
planned in five phases:

1. this foundation;
2. workspaces;
3. accounts;
4. system health;
5. error tracking.

The choices taken:

- Errors go in Writ's own table rather than self-hosted GlitchTip.
- Support access to a workspace's data is not built for now.
- Making someone a platform admin stays operator-only, in the database.

## Decision

- **The rule:** the panel shows facts about workspaces and accounts:
  counts, names, kinds and billing. It never shows what is inside a
  workspace. Being a platform admin still grants no access to any
  workspace (decision 0005).
- **Admin checks happen in the database.** A new
  `is_platform_admin()` checks the caller: a platform admin whose
  account is not locked. Each panel function is SECURITY DEFINER and
  checks the caller first:
  - `platform_workspace_counts`
  - `platform_tenant_names`
  - `platform_account_counts`
  - `platform_user_names`

  Each turns `app.platform_scan` on for its one query. New policies
  (`tenants_platform_scan`, `users_platform_scan`) let the functions'
  owner read across workspaces and accounts only while that is on, as
  mailing reviews do.
- **`platform_audit_log`, a new table that is platform-scoped,** neither
  a tenant's nor a user's:
  - Platform admins read all of it and write only as themselves.
  - Triggers refuse update, delete and truncate.
  - The retention purge never touches it.
- **Package `adminlog` records it** (`adminlog.Record`, in the change's
  own transaction). It imports no other module, so `auth`, `tenants`
  and `messaging` can all use it. Recorded so far:
  - `account.locked` and `account.unlocked`, with the reason;
  - `workspace.billing_set`, with the reason and status;
  - `mailing.review_approved` and `mailing.review_refused`, with the
    workspace.

  The actions are constants in `adminlog`. The web app words each one,
  and a test reads that file.
- **Package `platform` serves the panel.** It owns no tables and reads
  through each owning module's Go functions, in one
  `database.WithUser` transaction:
  - `GET /v1/admin/overview`:
    - workspaces by kind and by billing status, those new this week and
      trials ending this week;
    - accounts: in all, locked, platform admins and new this week;
    - mailings waiting for review;
    - background jobs that failed in the last 24 hours
      (`jobs.FailedSince`, a count from River's table).
  - `GET /v1/admin/activity`: the log, newest first, paged by cursor,
    naming who acted, the account it was done to and the workspace.

  Anyone else gets 403 permission_denied, as the other admin
  endpoints do.
- **Web:** `/app/admin`, opened from the workspace menu's "Admin panel",
  has three tabs: Overview, Mailing reviews (moved from `/app/reviews`,
  which now redirects) and Activity. Times are on Toronto's clock and
  say so.

## Not done yet

- Confirming identity before a change ("who are you", as in Settings →
  Your sign-in) comes with phase 2, when the panel gains its first
  action of its own: suspending a workspace. Phase 1's only actions are
  the mailing reviews that already existed.
- Phases 2–5.

**Added 2027-01-02:** one middleware (`httpserver.RequirePlatformAdmin`) refuses
everything under `/v1/admin/` to anyone who is not a platform administrator,
before the request is read. The handlers and database functions still check.
A test reads the operations from the spec and tries each as an ordinary user.
