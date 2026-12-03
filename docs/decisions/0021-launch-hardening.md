# 0021: Rate limits, locking accounts, and the purge tool

Date: 2026-12-02

Three things the launch checklist asked for (docs/before-launch.md),
all on the API side. Built while the user was away; review it.

## Rate limits

- **Redis, through `REDIS_URL`.** Counts live in Redis (go-redis and
  redis_rate, a GCRA limiter), so every API task shares them. Without
  `REDIS_URL` nothing is limited, which is how tests and a bare
  `make run` work. `make redis-up` starts one locally on port 63790.
- **Two limits.** Requests with no token are counted per client address,
  120 a minute: that covers the public endpoints and anyone probing
  without signing in. Requests with a token are counted per user, 600 a
  minute, after the token is verified: colleagues in one office share an
  address, and the web app's own server calls the API for everyone. The
  probes are never counted.
- **The client address** is the connection's, or, behind
  `TRUSTED_PROXY_HOPS` proxies (1 behind the load balancer), the entry
  that many places from the end of `X-Forwarded-For`. Anything earlier in
  the header was written by the caller.
- **Over the limit:** `429`, code `rate_limited`, with `Retry-After`.
- **Redis down: requests go ahead.** An outage of Redis must not become
  an outage of Writ. It is logged at most once a minute. Keys are hashed,
  so Redis never holds an address or a user id in the clear.

## Locking an account

- `POST /v1/admin/accounts/lock` and `/unlock`, with an email address and
  a reason, for **platform administrators** only. They set the kill
  switch of decision 0004 (`users.disabled_at`), so shutting someone out
  no longer needs database access.
- The API role still cannot change that column. It calls
  `set_account_disabled`, a narrow SECURITY DEFINER function like
  `provision_user` (migration 00022), which checks again that the caller
  is a platform administrator whose own account is not locked, refuses
  the caller's own account, finds exactly one account by address (more
  than one is a `409`; lock it in the database), and changes nothing but
  `disabled_at`.
- The change is the **account's own security event**, as before, now
  with who made it and the reason. Locking an account that is already
  locked records nothing.
- Errors never repeat the address.

## The purge tool

Writ marks rows deleted and keeps them; nothing in the application
deletes for good. `cmd/purge` is the one way rows go. It ships in the API
image as `/purge` and connects as **writ_owner**.

- `purge erase -tenant ID -person ID -reason TEXT` erases a person who
  asked to be: the person and everyone merged into them, their emails,
  phones, tags, field values, consent history and cases (with notes and
  history), their household if no one else lives there, and every import
  and export file of the tenant, since any of them could hold the person.
  Imports not yet committed become `expired`. It refuses while an import
  is being committed, which could create the person again. The audit log
  keeps `person.erased`, with the person's id and the reason.
- `purge retention`, to run daily, removes:
  - people and cases **deleted more than 90 days ago** (until then they
    can be restored);
  - import files and previews **30 days** after the import last changed
    (counts stay; an import never committed becomes `expired`);
  - audit events and security events **older than two years**.
  Each tenant is one transaction, and a tenant that lost anything gets a
  `retention.purged` audit event with the counts.
- **The database decides.** Migration 00023 adds `purging()`, true only
  when the session is writ_owner and the transaction set `app.purging`
  (`database.WithPurge`). Only then do the append-only tables accept a
  DELETE (never UPDATE or TRUNCATE), and only then does the tool see
  every tenant and every user's security events. writ_app has no DELETE
  privilege and gains none; setting the flag itself does nothing.
- **The module rule holds.** `purge` owns no tables; it calls each
  module's purge functions (`contacts.PurgePeople`,
  `cases.PurgeCasesOf`, `imports.ClearFiles`, `exports.ExpireAll`,
  `audit.PurgeBefore`, `auth.PurgeSecurityEventsBefore`).
- The periods are a starting point, not legal advice: ask the same
  lawyer as decision 0008 before launch.

## Not done

- Redis in the Terraform, and `purge retention` as a daily scheduled
  task: with the rest of the infrastructure.
- No screen for locking accounts: platform administrators use the API.

## Later: an erased person stays erased

Before this, someone erased on request came back with the next
spreadsheet that still had them in it. Now:

- **Erasing keeps fingerprints.** Before the people go, `purge erase`
  keeps one fingerprint per email address (lower case) and phone number
  (E.164) they had, in `erased_fingerprints` (migration 00035, module
  contacts: `contacts.RememberErased`). A fingerprint is SHA-256 over a
  fixed label, the tenant's id, the kind and the value; the value is not
  kept. The count is in the tool's output and the `person.erased` audit
  event (`fingerprints`).
- **Imports skip them.** A check matches each row's addresses and
  numbers (`contacts.MatchErased`). A row that matches a fingerprint, and
  no one known now, is **erased**: counted in the check's `erased`, not in
  `ok`, left out of the preview (its names are not shown again) and never
  created; the commit counts it as skipped, and `import.committed` says
  how many (`erased`). The import screen says how many rows were skipped
  this way.
- **Someone known again is not blocked.** If the person is in the tenant
  again (they signed up through a form, or staff added them by hand), a
  row with their details is an ordinary duplicate. Signup forms and
  adding by hand never check fingerprints: both are the person's own new
  request or a member's deliberate choice, not an old list.
- **Only the purge writes them.** writ_app may only read its tenant's
  rows; writ_owner may insert only while purging, in the tenant being
  erased. Rows are never changed or removed: they are the record that the
  person asked to be forgotten. Retention purges keep no fingerprints,
  since deleting a person is not a request to be forgotten.
- **What it is not.** A fingerprint is not secret from someone who can
  read the database and guess addresses: it keeps an erased person out,
  it does not hide that someone was erased. Another tenant's fingerprints
  never match, since the tenant is part of the hash.
