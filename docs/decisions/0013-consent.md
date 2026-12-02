# 0013: Consent per channel

Date: 2026-12-01

The PRD's "Consent per channel" requirement (section 6.2): opted in,
opted out or not asked, per person and channel, with the source and date
of every change. Decided while the user was away; review it.

## Decisions

- **Four channels:** `email`, `sms` (texts), `phone` (calls) and `mail`
  (letters and printed newsletters). Texts and calls come in phase 2, but
  offices already collect consent for them.
- **Three statuses:** `opted_in`, `opted_out` and `not_asked`. A person
  with no history on a channel is `not_asked`. Recording `not_asked` puts
  a person back, for a consent recorded by mistake.
- **A history, not a field.** Every change is a row in `consent_events`
  with its channel, status, source, an optional note, when it happened
  (`occurred_at`) and who recorded it. A person's consent now is their
  latest change by `occurred_at`, then by id. So a paper form from last
  week typed in today does not override an opt-out given yesterday.
- **Append-only,** like `audit_log`: the application role may SELECT and
  INSERT, there are policies for those only, and the table has no
  `updated_at`. A mistake is put right by recording another change. The
  table is its own record, so changes are not also written to the audit
  log.
- **Sources:** `signup_form`, `in_person`, `phone_call`, `email`,
  `letter` and `other` may be given by a member of the team. `import` and
  `unsubscribe_link` are for Writ itself (CSV import, and the link in
  every mailing), so a client cannot claim them.
- **`occurred_at`** defaults to now and may be in the past, never in the
  future (the database allows five minutes for clocks that disagree).
- **The person shows their consent now** (`consent` on every person),
  and `GET /people/{id}/consent` pages through the history, newest first.
  Recording takes `person.write`; reading, `person.read`.

## Open questions

- **Express and implied consent under CASL.** CASL distinguishes them,
  and implied consent expires. Whether an office's or a campaign's
  messages are commercial electronic messages at all is for the election
  lawyer (docs/before-launch.md). The history records how consent was
  given, so either answer can be applied to it later.

## Follow-ups

- Mailings send only to people opted in to email, and the unsubscribe
  link records `opted_out` with source `unsubscribe_link` and no
  recorder.
- Lists can filter on consent.
- CSV import records consent with source `import`.
