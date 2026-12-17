# 0093: Writ's emails in one language, the workspace's

Date: 2026-12-17

Status: accepted (2026-12-17).

Writ's own emails for a workspace (invitations, the case reminder,
trial, suspension, breach and mailing-review notices, a mailbox that
needs connecting again, a broken sending domain) were written in
English and French together, the workspace's language first. People
found the second language noise. An office that works in English wants
English; one that works in French wants French.

## Decision

- Every email Writ writes for a workspace is in one language: the
  workspace's `default_locale`, English unless an owner or admin chooses
  French. It already exists, is set at creation (English by default) and
  is changed through PATCH /v1/tenants/{tenant_id}, audited.
- Workers read it with `tenants.LocaleOf` in the same transaction that
  reads the workspace's name, and record it as the send's `language`.
- Emails about a person's own account (sign-in codes, password resets,
  sign-up) use that person's language, alone. Platform alerts to Writ's
  administrators are in English only.
- Mailings, automatic messages to contacts and test sends are
  unchanged: they keep the languages they are written in, and each
  contact gets their own language when the mailing has both.
- Web: Settings -> Email language (owners and admins change it,
  everyone else sees it), under the time zone.

## Consequences

- A French-speaking invitee of an English workspace gets English. The
  workspace chooses for its team, as it does its time zone.
- Changing the setting affects emails sent from then on, not ones
  already queued and sent.
