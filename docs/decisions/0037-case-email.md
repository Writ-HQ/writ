# 0037: Email forwarded to cases

Date: 2026-12-06

Constituents write to the office by email, and the conversation that
matters for a case lives in a staff member's inbox: the request, the
agency's reply, the scanned letter. Copying it into notes by hand loses
the attachments and is rarely done. Connecting each staff member's
mailbox (Microsoft 365 or Google) would read far more than casework and
needs each office's IT to consent. Forwarding needs nothing but an
address. Written before staging has been applied: nothing here has run
against real SES (see "Not verified").

## How it works

- **Each tenant has one secret forwarding address**,
  `<slug>-<12 random characters>@<INBOUND_DOMAIN>` (table
  `case_mailboxes`), made the first time someone asks for it
  (`GET /v1/tenants/{tenant_id}/case-mailbox`, owners, admins and staff).
  The slug lets the team recognise it; the random part (about 60 bits)
  stops anyone guessing another office's. Owners and admins can replace it
  (`POST .../case-mailbox/rotate`, `mail_settings.manage`); the old one
  stops at once. A `+tag` after the local part is ignored.
- **Only a member who works on cases, writing from their own verified
  address, is accepted.** The sender is the message's `From`, matched
  (case-insensitively) against the verified emails of the tenant's active
  members who are not locked, whose role has `case.write`. Everything else
  is refused and dropped: strangers, volunteers, members of other tenants,
  and a member's other addresses. The address is a secret, not the lock.
- **The sender must be proven: DMARC must pass**, and SES's virus scan.
  SPF and DKIM alone are not enough: SPF checks the envelope sender and
  DKIM any signing domain, and a forger passes both for their own domain
  while writing a member's address in `From`. Only DMARC requires one of
  them to pass for the `From` address's domain. So a member whose domain
  publishes no DMARC record cannot forward until it does (Gmail, Outlook.com
  and the House of Commons' and legislatures' domains publish one; the
  pilot office's must be checked). This is why the member's own address,
  not the constituent's, is checked: a forward is sent by the member.
- **`[Case #12]` or `[Dossier no 12]` in the subject files it on that
  case** (also `n°`, `nº`, no `#`, any case). A number that is not a case
  of this tenant, or none, leaves it **waiting to be filed** (`GET
  .../case-emails?filed=false`), and anyone with `case.write` files it by
  number (`POST .../case-emails/{id}/file`). Filing records `email_filed`
  in the case's history and audits `case_email.filed`.
- **Attachments that are documents become the case's documents**: PDF,
  JPEG, PNG or HEIC by their bytes, at most 5 MB, as decision 0036
  (scanned the same way, with `email_id` in their audit event). Everything
  else (Word files, spreadsheets, archives, calendar invitations) is
  listed by name, type and size, and never kept.
- **What is kept**: the subject (998 characters at most), the text (plain
  text, or HTML turned into text; a message forwarded as an attachment
  appended under "Forwarded message"; 200,000 characters at most), and the
  attachments' list. While an email waits, the whole message is kept in the
  file store (`tenants/<tenant>/mail/<id>.eml`, tag `kind=mail`) so its
  attachments can be made documents when it is filed; filing deletes it.
  Filed email keeps no message, only the text.
- **The same message twice is one email** (unique per tenant by
  `Message-ID`, or a hash of the message without one).
- Owners and admins delete an email (`case.delete`); documents made from
  it stay on the case.

## Receiving

- **SES receiving in ca-central-1** (supported there): a receipt rule for
  the domain, TLS required, spam and virus scanning on, writes the message
  to a private inbound bucket (expires after a day) and notifies an SNS
  topic, which feeds an SQS queue (with a dead-letter queue and alarm).
  The worker (package `mailin`) checks SNS's signature as for SES's events
  (decision 0028), reads the message from the bucket (15 MB at most),
  hands it to `cases.Receiver`, and deletes it from the bucket.
- The notification carries the message's headers; the queue is encrypted.
  The SNS topic is not (SES cannot publish to a topic under an AWS-managed
  key); it is SES's only and holds nothing once delivered.
- **The mailbox is found without a tenant**: `find_case_mailbox` (SECURITY
  DEFINER, as `find_social_account`, decision 0024) returns the tenant of
  exactly one local part. Everything after runs in that tenant
  (`database.WithSystem`); the sender is found through
  `auth.ActiveUsersWithEmail` and `tenants.ActiveRoles`.
- **Nothing from a message is logged or audited**: not an address, subject
  or name. A refusal is logged with its reason (`no_mailbox`,
  `not_authenticated`, `unreadable`, `not_a_member`) and, when the tenant
  is known, audited as `case_email.refused`, so an office can be told why a
  forward did not arrive.
- **Development**: `INBOUND_DIR`, a folder of `.eml` files the worker reads
  every five seconds, recipients from `Delivered-To`, `To` and `Cc`, every
  check passed. `INBOUND_DOMAIN` is set on the API (to show the address)
  and the worker; without it the address is `503 provider_not_configured`.

## Retention

- Email waiting to be filed for 30 days is removed by `purge retention`,
  row and message (`cases.UnfiledEmailKept`); the bucket's `kind=mail`
  rule removes any message left after 35 days.
- Deleted email is removed 90 days later, as other deletions.
- Filed email goes with its case: erasing a person, or purging a deleted
  case, removes the email on it.

## Not verified

- Nothing has run against real SES: the notification's shape, the
  verdicts real mail programs produce, and what Exchange's forwarding does
  to SPF (DKIM then has to pass). `before-launch.md` lists the checks.
- Receiving needs a person to verify the domain, set its MX record and make
  the rule set active.

## Not done

- Writ does not reply by email from a case, and does not read the
  constituent's own address to suggest a person: a forward's `From` is the
  member, and the constituent is somewhere in the text.
- No per-member addresses: one per tenant is enough to start.
