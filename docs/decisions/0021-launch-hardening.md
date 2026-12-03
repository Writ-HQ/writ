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
  contacts: `contacts.RememberErased`). A fingerprint is a keyed MAC of
  the tenant's id, the kind and the value (see the update below); the
  value is not kept. The count is in the tool's output and the `person.erased` audit
  event (`fingerprints`).
- **Imports skip them.** A check matches each row's addresses and
  numbers (`contacts.MatchErased`). A row with a value that matches a
  fingerprint and that no live person has is **erased** (the rule is in
  the update below): counted in the check's `erased`, not in
  `ok`, left out of the preview (its names are not shown again) and never
  created; the commit counts it as skipped, and `import.committed` says
  how many (`erased`). The import screen says how many rows were skipped
  this way.
- **Someone known again is not blocked.** If the person is in the tenant
  again (they signed up through a form, or staff added them by hand), a
  row with the details they have now is an ordinary duplicate. Signup forms and
  adding by hand never check fingerprints: both are the person's own new
  request or a member's deliberate choice, not an old list.
- **Only the purge writes them.** writ_app may only read its tenant's
  rows; writ_owner may insert only while purging, in the tenant being
  erased. Rows are never changed or removed: they are the record that the
  person asked to be forgotten. Retention purges keep no fingerprints,
  since deleting a person is not a request to be forgotten.
- **What it is not.** It does not hide that someone was erased: the rows
  are counted per tenant. Another tenant's fingerprints never match,
  since the tenant is part of the MAC.

## Update 2026-12-04: keyed fingerprints, value by value, and restores

Review of the first version found three gaps. All three are closed in
the same pull request, before the table was ever deployed, so no
fingerprint of the first form (`writ-erased-v1`, plain SHA-256) exists
anywhere and nothing needs converting.

- **Fingerprints are keyed: HMAC-SHA256 under `ERASURE_KEY`.** Plain
  SHA-256 of a label, the tenant id (stored in the same row) and the
  value could be reversed from a copy of the database: there are about
  two billion Canadian numbers in E.164 form, and email addresses fall
  to a dictionary, so an erased person's details would still be personal
  information in every backup. Now a fingerprint is
  HMAC-SHA256(key, `writ-erased-v2` NUL, tenant id, kind NUL value). The
  key is configuration (`ERASURE_KEY`, base64 of at least 32 random
  bytes: `openssl rand -base64 32`), held in AWS Secrets Manager when
  deployed and in `.env` locally, and never in the database; without it
  a fingerprint cannot be tested against guesses. The tenant id and kind
  stay in the input so that a fingerprint means nothing in another
  tenant or as another kind.
- **Fail closed.** The API (`config.Load`) and the worker (which commits
  imports) refuse to start without a valid key; `purge erase` refuses to
  run without it (`purge retention` keeps no fingerprints and does not
  need it). In code, the zero `contacts.ErasureKey` makes every record,
  match and restore check fail with `contacts.ErrNoErasureKey`. Nothing
  ever falls back to an unkeyed hash. All three must have the same key.
- **Rotating `ERASURE_KEY`.** The values are not kept, so fingerprints
  cannot be re-keyed: a new key means the old fingerprints stop matching.
  Rotate only if the key is exposed. The approach, not built yet: give
  the new key a new label version (`writ-erased-v3`), keep the old key as
  `ERASURE_KEY_PREVIOUS`, write new fingerprints under the new key only,
  and check every value under both keys (a `key_version` column, or
  simply both MACs in the `= ANY` match) for as long as old fingerprints
  exist, which is for good unless the people are erased again. An
  exposed old key still lets someone with a backup test guesses against
  the old rows; that is the cost of the leak, and is a breach to assess.
- **Value by value, not row by row.** The first version called a row a
  duplicate, and so not erased, if any of its values belonged to someone
  live. An erased person's household landline still on another member
  then let a row with the erased person's name and erased address in,
  and with `on_duplicate` create, they came back. Now each of a row's
  addresses and numbers is judged on its own: a value is erased if it
  matches a fingerprint and no live person in the tenant has it. A row
  with any erased value is erased (never imported, whatever
  `on_duplicate` says, and left out of the preview). A value that a live
  person has counts as theirs, so a row of the live person's own details
  (Bob, with the shared landline) is an ordinary duplicate, and a row
  whose only match is the shared landline is too. A row that carries a
  live person's address and also an erased number is erased: an import
  never changes a live person, so skipping it takes nothing from them,
  and importing it would bring the erased number back.
- **Restores are checked by the same rule.** A deleted record of the
  same person that was never merged into them is not in the erasure set,
  and `POST /people/{id}/restore` used to bring it back. Now a restore is
  refused with `409` and the new code `person_erased` (worded in English
  and French in the web app) when the record has an email address or
  phone number that matches a fingerprint and that no live person has.
  We chose refusing over having the erasure also remove deleted records
  with the same values: matching other records by value would also catch
  other people (household members sharing a landline), and erasing them
  is not something the purge tool should guess at. The refused record
  stays deleted and the daily retention purge removes it after 90 days,
  as it does every deleted person.
- **What the `erased` count tells.** The import check's `erased` count
  tells an owner or admin of that tenant (only they hold `import.manage`)
  whether an address or number in their own file was erased in their own
  tenant; `person_erased` tells staff the same about a deleted record.
  This is accepted: it is the tenant's own data and its own erasure, and
  nothing crosses tenants.
