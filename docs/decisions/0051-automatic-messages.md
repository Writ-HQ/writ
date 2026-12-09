# 0051: Automatic messages

Date: 2026-12-10

Issue #120. Offices and campaigns want Writ to send a few messages on its
own: a welcome when someone signs up, a birthday email, and a nudge when
a case has gone quiet. Each is a switch a workspace turns on; every
switch starts off.

## What it does

- **Three switches** (table `automatic_messages`, migration 00049, one row
  per tenant and kind once saved): `welcome`, `birthday` and `case_quiet`.
  GET and PUT `/v1/tenants/{tenant_id}/automatic-messages[/{kind}]`.
  Owners and admins manage them (`mail_settings.manage`); staff and
  volunteers get 403. The web page is Email → Automatic messages
  (`/app/email/automatic`).
- **Welcome**: sent once when someone confirms a signup form. The confirm
  enqueues `automatic.welcome` in its own transaction, only if the switch
  is on.
- **Birthday**: on the day and month held in a date custom field the
  workspace picks; 29 February birthdays fall on 28 February in other
  years.
- **Quiet-case reminder**: to the member assigned a case that has had no
  activity for 14 days (cases.QuietDays) and is not closed. Writ writes
  it, in English and French; it gives the case number and a link, never
  the person or the subject. Only cases that went quiet in the last week
  are reminded of, so turning the switch on does not send a backlog.
- The welcome and birthday texts are the workspace's, in English, French
  or both, with `{first_name}` filled in (or removed with the space
  before it); a person gets their language, as mailings do.

## Rules

- **Consent**: a person is sent a welcome or birthday email only if
  opted in to email (not merely "not asked"), not suppressed, with an
  address. Each carries the sender details and a one-click unsubscribe
  link, which works as a mailing's (find_automatic_unsubscribe); bounces
  and complaints are recorded the same way.
- **At most once per occasion**: `automatic_sends` is unique on (tenant,
  kind, occasion, email). Occasions are `signup:<submission>`,
  `birthday:<year>` and `case:<id>:<quiet since>`. A send the provider
  failed is put back to `retry` and River tries again; a rejected one is
  `failed` and never retried.
- **When**: an hourly periodic job (`automatic.scan`, through
  automatic_messages_on(), which tells only which tenants have which
  switch on) enqueues per-tenant `automatic.daily` jobs, unique per hour.
  These send only between 9 a.m. and 8 p.m. on the tenant's clock.
- **Audit**: each send is `automatic_message.sent` (by Writ, no user;
  metadata the kind only), each change `automatic_message.updated`.
- **Erasure**: erasing a person removes their sends; the retention purge
  removes the sends of people it removes. Reminders to members stay.
- messaging cannot import cases (cases → mailin → messaging), so the
  worker passes `cases.QuietAssignedCases` in as a function.

## Not yet

Thanking new supporters (needs donations), appointment reminders (needs
events), texting back after a missed call (needs SMS) and review requests
(business pack) are left for when those features exist.
