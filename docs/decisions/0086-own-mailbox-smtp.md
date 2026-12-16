# 0086: Sending from your own mailbox (SMTP)

Date: 2026-12-14

Status: accepted. Steps 2 (connecting a mailbox, and invitations from
it; issue #231) and 3 (one-to-one email; issue #232) below are built;
step 4 is not.

Today every email Writ sends for a workspace comes from Writ's own
address (`MAIL_FROM`, through SES or the folder stand-in), with the
workspace's name and reply-to. Offices want their email to come from
their own addresses: an invitation from `jordan@riverside-office.ca`,
not from Writ. This decision lets each owner, admin and staff member
connect the mailbox they already use, with any provider, and send from
it.

## What comes from a connected mailbox

- **Invitations.** When the person inviting has a working mailbox, the
  invitation goes out from it. Otherwise Writ sends it from its own
  address, as now. The email's text does not change.
- **One-to-one email** from a person's page or a case (part 3 of the
  work): written in Writ, sent from the writer's mailbox, and recorded
  on the person's timeline as an email activity. It needs a working
  mailbox and is never sent from Writ's address instead.

## What stays as it is

- **Mailings and automatic emails** (welcome, birthday, membership
  reminders, event, petition and shift confirmations) keep going
  through Writ's mail service, which reports bounces and complaints,
  adds the one-click unsubscribe, and is not held to a mailbox's daily
  limit. Sending them from the workspace's own domain is a separate,
  later decision (part 4): the workspace adds DNS records once, and SES
  sends as its domain.
- **Sign-in and account email** (codes, password resets, security
  notices, the trial and suspension notices) always comes from Writ:
  it is about the person's Writ account, not the workspace's work.

## Connecting

- **Who:** owners, admins and staff, each for themselves (permission
  `mailbox.manage_own`). Nobody connects, sees or sends from another
  person's mailbox, owners included. Volunteers cannot connect.
- **One per person per workspace.** A person in two workspaces connects
  in each; a mailbox is never shared between workspaces, because they
  may be opponents.
- **What is asked** (Settings, Your email): the address to send from,
  the name to show, the SMTP server and port, the user name and the
  password. Providers that need an app password (Gmail with two-step
  verification, iCloud, Yahoo) are named on the page. Microsoft 365
  organisations may have turned off password sign-in for SMTP; the
  page says so, and such a person cannot connect (Microsoft sign-in can
  be added later without changing the rest).
- **A test before saving.** Writ connects, signs in and sends a test
  email to the address itself. Only if that works is the mailbox saved;
  otherwise the person sees which step failed (`connection_failed`,
  `tls_required`, `sign_in_refused`, `sender_refused`, `timeout`).
- **Encryption is required:** port 465 (TLS from the start) or 587
  (STARTTLS, refused if the server does not offer it), with the
  server's certificate checked. Port 25 and unencrypted servers are
  refused.

## Server-side request forgery

The API (testing) and the worker (sending) connect to a server the
person chooses, from inside the VPC. The same rules as webhooks
(decision 0059) apply:

- the server's name may not be `localhost`, `*.internal` or `*.local`,
  or an IP address that is not on the internet;
- the dialer refuses every address that is not public (loopback,
  private, link-local, shared, multicast, unspecified), checked on the
  address actually dialled, after DNS (`address_not_allowed`);
- only ports 465 and 587; environment proxies are ignored.

## Storage

- **Table `mailboxes`** (tenant-scoped, under row-level security like
  every tenant table): tenant, user, address, display name, host, port,
  user name, the sealed password, `verified_at`, `needs_reconnect_since`,
  `last_used_at`, `created_at`, `updated_at`, `deleted_at`. A test
  proves another tenant can neither read nor write it.
- **The password is sealed** with a new key, `MAILBOX_SECRET_KEY`
  (AES-256-GCM, bound to the tenant and mailbox), as webhook secrets are
  with `WEBHOOK_SECRET_KEY`. Writ has to sign in with it, so it cannot
  keep a hash. It is never returned by the API, never shown after
  saving, and never logged. Without the key the API answers
  `503 provider_not_configured` and the worker sends from Writ's
  address.
- **Disconnecting** blanks the sealed password at once and marks the
  mailbox deleted; the retention purge removes it after 30 days.
- **Leaving the workspace** disconnects the person's mailbox there
  (`tenants.Service.OnMemberRemoved`), and so does closing their
  account.

## Sending

- **As a River job,** enqueued in the change's transaction like every
  send (args: tenant, user and ids, never the address or text).
- **Headers:** `From` is the connected address and name; no tracking,
  no Writ link added. Invitations keep their text and link.
- **A limit of 200 emails a day per mailbox**, on the workspace's
  clock, well under providers' own limits. Past it, invitations go from
  Writ's address and one-to-one email waits for the next day with a
  message saying so.
- **When the provider refuses the password,** the mailbox gets
  `needs_reconnect_since` and the person is told on the page and by an
  email from Writ (nothing more than a link). Until they reconnect,
  invitations go from Writ's address and one-to-one email is refused
  (`409 mailbox_needs_reconnect`). Other failures are retried, as for
  other mail jobs.
- **A read-only or suspended workspace** sends nothing from a mailbox
  (`tenants.ReadOnlyNow`), and connecting is refused like any change.
- **Network:** the tasks reach the internet through the NAT; outbound
  465 and 587 are allowed (AWS limits only port 25).

## Audit and logs

- `mailbox.connected`, `mailbox.disconnected` and
  `mailbox.needs_reconnect` are audited in the workspace. Sends are
  audited as their feature already does (invitations), and one-to-one
  email as `email.sent`.
- Logs carry the mailbox's id and the error's kind only: never the
  address, server, user name, password or message.

## Order of the work

1. This note.
2. Connecting a mailbox (API, table, sealing, the test, Settings page)
   and sending invitations from it.
3. One-to-one email from people and cases, on the timeline.
4. Mailings and automatic emails from the workspace's own domain
   (its own decision).

## Before launch

- A lawyer to confirm that one-to-one email from a staff member's
  mailbox needs no unsubscribe link under CASL, as Writ assumes for
  messages a person writes to one recipient about their own matter.
- `MAILBOX_SECRET_KEY` is in Terraform (`own_mailboxes_enabled`, an
  empty secret a person fills, with egress on 465 and 587); set it as in
  runbooks/staging.md, "Turning on own mailboxes". Plan-tested only.

## As built (step 2)

- API: GET, PUT and DELETE `/v1/tenants/{tenant_id}/mailbox` (package
  mailboxes; permission `mailbox.manage_own`). PUT sends the test email
  first and saves nothing unless it arrives; a failure is 422 with the
  step that failed (connection_failed, tls_required, sign_in_refused,
  sender_refused, timeout, address_not_allowed). Without
  `MAILBOX_SECRET_KEY` GET says `available: false` and PUT is 503
  provider_not_configured. DELETE works in a read-only workspace.
- Table `mailboxes`: one live row per person per workspace; the password
  sealed under `MAILBOX_SECRET_KEY` with the tenant and mailbox as
  additional data; blanked on disconnecting or leaving the workspace,
  and the row purged 30 days later (`purge retention`).
- Invitations: `messaging.InvitationWorker` asks `mailboxes.SendAs`
  first. It sends from Writ instead with no key, no working mailbox, the
  day's 200 used, a read-only workspace, or a refused sender or
  recipient; a refused password marks the mailbox needs_reconnect
  (audited) and the job `mailbox.reconnect_notice` emails its owner once.
  Other failures are retried, and after three tries the invitation goes
  from Writ.
- Web: Settings -> Your email (/app/settings/email).

## As built (step 3)

- API: POST and GET `/v1/tenants/{tenant_id}/people/{person_id}/emails`
  (package mailboxes). Sending needs `person.write` and
  `mailbox.manage_own`, and `case.write` with a `case_id`, which must be
  a case of the person's; `to` must be one of the person's addresses.
  `409 mailbox_required` without a mailbox, `409
  mailbox_needs_reconnect` once its password was refused. GET lists the
  caller's own emails to the person that have not gone (30 days, 20 at
  most).
- Table `mailbox_emails`: queued, waiting (the mailbox's 200 for the day
  are used; it goes at the start of the next day on the workspace's
  clock, as a River job scheduled then or snoozed), sending, sent or
  failed with a reason. Sent ones are blanked: the timeline holds them.
  Merging moves them, erasing deletes them, and `purge retention` deletes
  those finished 30 days ago.
- The job `mailbox.email` marks the email sending before it leaves, so
  a try that stops in the middle is never sent again (it becomes
  `uncertain`). A refused password marks the mailbox (as for
  invitations); a refused recipient or sender fails at once; anything
  else is tried five times. Nothing is ever sent from Writ's address
  instead, and nothing from a read-only workspace.
- Once sent, in one transaction: an email activity on the person's
  timeline (the subject as its summary, the text as its details), an
  `email_sent` entry in the case's history (with the activity's id), and
  `email.sent` in the audit log.
- Web: "Write an email" on the person page and the case page, which says
  why and links to Settings -> Your email without a working mailbox,
  warns (but sends) when the person opted out of email, and lists the
  writer's emails that have not gone on the person page.
