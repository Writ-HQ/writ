# 0056: API keys

Date: 2026-12-10

Customers want their own tools to reach Writ: a website's signup form, a
spreadsheet sync, a script that opens cases. Signing in through Zitadel
does not suit a script. Issue #128 asks for per-workspace API keys; this
is the first of its three parts (webhooks and public API docs follow).

## What a key is

- **A key acts as the member who made it.** It is not a separate member
  or a service account. Requests made with it run as that user, so
  row-level security, the audit actor and the people shown in lists stay
  as they are. Its role is the lower of the role chosen for the key and
  the maker's role now: demote the maker and the key loses power with
  them.
- **A key works in its own workspace only**, and only for the operations
  marked `x-writ-api-key: true` in the spec: people, consent, households,
  relationships, organisations, tags, lists, custom fields (read), cases
  and notes, signup forms and mailings (read), and the workspace itself.
  Anything else (the team, invitations, keys, exports, imports, the
  audit log, files, `/v1/me`) is 403. Another workspace, even one the
  maker belongs to, is 404, like an unknown path. A test pins the list to
  the spec.
- **It ends** when it is revoked, when it expires (up to two years; no
  expiry is allowed), when its maker leaves the team (404 and "inactive"
  in the list), or while its maker's account is disabled (401
  account_disabled).

## How it is kept

- `writ_` followed by 32 random bytes in base64url, shown once when made.
  Only its SHA-256 is stored (`api_keys.secret_hash`), with the first 11
  characters (`prefix`) to tell keys apart. A long random secret needs no
  slow hash.
- Owners and admins manage keys (`api_key.manage`); a key's role is at
  most its maker's and never owner. A workspace has at most 25 live keys
  (409 `too_many_api_keys`).
- The API tells keys from Zitadel tokens by the prefix. It finds a key
  through `find_api_key`, a SECURITY DEFINER function like
  `find_social_account`, since the workspace is not known until the key
  is.
- Every use sets `last_used_at` (at most once a minute) and counts a
  request in `api_key_uses` (one row per key a day), shown as
  `requests_last_30_days`. Rate limiting counts per key. `purge
  retention` deletes usage rows older than a year (added 2026-12-11).
- Making and revoking a key are audited (`api_key.created`,
  `api_key.revoked`); every event recorded during a request made with a
  key carries `api_key_id` in its metadata.

## Web

Settings → API keys (`/app/settings/api-keys`), for owners and admins:
make a key (name, role, expiry of 30, 90 or 365 days or never), copy it
once, see when each was last used and how often, and revoke it.

## Not yet

- Keys cannot be renamed or rotated in place: make a new one and revoke
  the old.
