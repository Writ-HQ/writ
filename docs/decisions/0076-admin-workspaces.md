# 0076: The admin panel, phase 2: workspaces

Date: 2026-12-12

## Why

Phase 1 (decision 0075) counted workspaces but could not list or open
one. Writ also had no way to stop a workspace that breaks the acceptable
use policy, short of locking every member's account, which also locks
them out of their other workspaces.

## Decision

- **The rule still holds:** the panel shows facts and counts about a
  workspace, never what is inside it.
- **A Workspaces tab** (`/app/admin/workspaces`) lists live workspaces,
  newest first (`GET /v1/admin/workspaces`):
  - each row shows the name, address (slug), kind, plan, whether it is
    suspended or read-only, how many active members it has, and when it
    was created;
  - it searches part of the name or slug and filters by kind, plan and
    suspension.

  A cursor holding an id pages it.
- **A workspace's page** (`GET /v1/admin/workspaces/{workspace_id}`)
  shows:
  - its facts: time zone, trial or grace end, suspended since;
  - its owners, by name and verified address;
  - its active members by role;
  - how many people it holds;
  - how many mailings it sent in the last 30 days, and to how many
    people.

  These are counts only.
- **New database functions,** each SECURITY DEFINER and checking
  `is_platform_admin()` first:
  - `platform_workspaces`
  - `platform_workspace`
  - `platform_people_count`
  - `platform_mailings_sent`
  - `set_tenant_suspended`

  They read through the policy `memberships_platform_scan` or by setting
  `app.tenant_id` for their one query, and then put it back. sqlc cannot
  tell that a function's result may hold nulls, so the queries return a
  flag beside each time that may be missing.
- **Suspending a workspace** (`POST .../suspend` and `.../unsuspend`,
  column `tenants.suspended_at`):
  - It makes the workspace read-only whatever it pays:
    `Billing.ReadOnly` is true while it is suspended. Everything that
    already stops for a read-only workspace stops: scheduled mailings
    and posts, automatic emails, auto-replies and accepting
    invitations. A mailing still sending is cancelled at its next batch
    (audited as `mailing.cancelled`, reason `suspended`), which a trial
    that ends mid-send does not do.
  - Changes are refused with a new code, `workspace_suspended`, rather
    than `workspace_read_only`, so the web app does not offer a plan.
  - Its team can still read and export.
  - A banner on every page says Writ suspended it.
  - The API role cannot set `suspended_at` (a trigger); only
    `set_tenant_suspended` can.
- **What a suspension records:**
  - The workspace's audit log gets `tenant.suspended` or
    `tenant.unsuspended`, without the reason.
  - The panel's activity gets `workspace.suspended` or
    `workspace.unsuspended`, with the reason.
  - Doing what is already done changes and records nothing.
- **The owners are told.** With `MAIL_FROM`, the job
  `workspace.suspension_notice` emails each active owner in English and
  French that Writ suspended the workspace, or lifted the suspension.
  The email never gives the reason. It is an automatic send of kind
  `suspension`, once per change and owner.
- **The admin confirms who they are first,** as for changing one's own
  sign-in methods:
  - The body carries the state that `/v1/me/sign-in-methods/confirm`
    gave, good for ten minutes, checked by `signin.Service.Confirmed`.
  - A missing or stale state is 400 `sign_in_expired`.
  - A server without Writ's own sign-in answers 503
    `provider_not_configured`.
  - The web app runs this through the same steps and cookies as
    Settings → Your sign-in.

## Not done yet

- **Changing a workspace's plan from the panel.** `POST
  /v1/admin/workspace-billing` exists, but it asks for no confirmation;
  the panel will offer it once it does.
- **Public pages keep working while suspended:** signup forms,
  petitions, volunteer shifts and unsubscribe links. Whether a
  suspension should close the first three is listed in before-launch.md.
- **Suspending needs Writ's own sign-in.** Until a deployed environment
  runs it, suspending there answers 503.
- Phases 3–5: accounts, system health and error tracking.
