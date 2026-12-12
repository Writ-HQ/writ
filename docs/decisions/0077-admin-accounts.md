# 0077: The admin panel, phase 3: accounts

Date: 2026-12-12

## Why

Phase 1 (decision 0075) counted accounts, and locking one still needed
its exact email address (decision 0021). Writ had no way to:

- find an account or see which workspaces it is on;
- answer a person's request to see what Writ holds about their account;
- close an account when its owner asks.

## Decision

- **The rule still holds:** the panel shows who an account is and the
  workspaces it is on, never what is inside a workspace.
- **An Accounts tab** (`/app/admin/accounts`) lists accounts, newest
  first (`GET /v1/admin/accounts`):
  - each row shows the name, address, whether a platform admin, the
    status (can sign in, locked, closed), how many workspaces it is an
    active member of, and when it was created;
  - it filters by status, platform admin and being on no workspace; the
    filters and an id cursor ride in the URL.
- **Searching by name or address** is `POST /v1/admin/accounts/search`:
  the text names people, so it goes in a body, never a URL, as for
  people in a workspace (decision 0012). The web page sends it through a
  server action.
- **An account's page** (`GET /v1/admin/accounts/{account_id}`) shows:
  - its language, creation and lock or close times;
  - each live workspace it is on, with its role, its membership's
    status, and whether it is the only owner;
  - the types and times of its latest 50 security events.
- **Locking and unlocking by id** (`POST .../lock`, `.../unlock`) work as
  locking by address does: the reason (at most 200 characters) goes to
  the account's security events and the admin activity. Unlike locking
  by address, the administrator confirms who they are first, as for
  suspending a workspace (decision 0076).
- **An access report** (`POST .../access-report`;
  `/app/admin/accounts/[id]/report`) answers a person's request to see
  what Writ holds about their account:
  - the account;
  - its workspaces and roles;
  - the workspaces it created;
  - the terms it agreed to;
  - every security event Writ still keeps, with its details.

  Opening it is recorded in the admin activity (`account.access_report`)
  before anything is read. What a workspace holds about the person is that
  workspace's own access report (decision 0042).
- **Closing an account** (`POST .../close`, with a reason of at most 500
  characters and a confirmation) runs three steps. Each can be run again,
  so closing again finishes one that stopped:
  1. **Off every workspace.** It is a removal like any other: the team
     is locked, the removal hooks run, invitations the person sent are
     revoked, and `member.removed` is recorded in the workspace's audit
     log, by the administrator, with `account_closed`.
  2. **Closed at Zitadel.** The login client cannot delete a user (it
     gets 403), so Writ:
     - disconnects the providers' accounts, so they can sign up again;
     - replaces the name, address and login name with placeholders
       made from the account's id (`closed-<id>@invalid`), which frees
       the address;
     - deactivates the user.
  3. **Closed in Writ.** `close_account` locks the account, blanks its
     name, address and picture, sets `users.closed_at` and records
     `account.closed`. The id stays, so what the person did in workspaces
     still reads. The admin activity records it with the reason.

  Closing is refused (409):
  - `last_owner` while the account is a workspace's only active owner;
  - `conflict` for one's own account or a platform administrator's (take
    the rights away first);
  - `account_closed` once it is closed.

  A closed account can no longer be locked or unlocked.
- **No "sign out everywhere."** Zitadel has no call that ends another
  user's sessions. A locked or closed account is refused on its next
  request anyway, as access tokens are checked against `disabled_at`
  every time.
- **Migration 00087:**
  - `users.closed_at`, which only `close_account` sets;
  - the event type `account.closed`;
  - the functions, each SECURITY DEFINER and checking
    `is_platform_admin()` first: `platform_accounts`, `platform_account`,
    `platform_account_workspaces`, `platform_account_events`,
    `platform_account_terms`, `platform_account_creations`,
    `set_account_locked` and `close_account`.

  The functions that read user-scoped tables set `app.user_id` to the
  account for the read and put it back.

## Consequences

- The operator no longer needs the database to answer an access request
  about an account, or to close one.
- Closing keeps the account's id and its security events until the
  retention purge removes them. Erasing those too would be a later
  decision.
- Zitadel keeps a deactivated user with placeholder details. Deleting it
  would need an instance-level service account, which Writ does not hold.
