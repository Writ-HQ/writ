# 0091: Mailings and automatic emails from the workspace's own domain

Date: 2026-12-17

Status: accepted (2026-12-17). Built in issue #233; see "As built" below.

Today a workspace's mailings and automatic emails go through Writ's SES
account from Writ's address (`MAIL_FROM`, such as
`no-reply@mail.writhq.ca`), with the workspace's name and reply-to
(decisions 0022, 0028). Decision 0086 lets a person send invitations
and one-to-one email from their own mailbox, and leaves the rest to this
note: offices want their newsletter to come from
`news@riverside-office.ca`. Those emails keep going through SES, which
reports bounces and complaints, carries the one-click unsubscribe and
has the sending limits a personal mailbox lacks. Only the address
changes.

## What comes from the workspace's domain

Once its domain is verified, everything Writ sends **for the workspace
to the people in it** is from `<local part>@<domain>`, with the
workspace's from name and reply-to as today:

- mailings, scheduled ones and A/B tests included;
- automatic emails: the welcome, birthdays, membership reminders;
- confirmations: signup forms, petitions, volunteer shifts, events.

These stay from Writ's address, because they are about the person's Writ
account or are Writ speaking to the team: sign-in and account email,
invitations (or the inviter's own mailbox, decision 0086), trial,
suspension, breach and review notices, the reminder about a quiet case,
error alerts, and the mailbox reconnect notice.

Until the domain is verified, and whenever it stops being verified,
everything goes from Writ's address as today. Nothing is held back
because of the domain.

## Settings → Sending domain

- **Who:** owners and admins (`mail_settings.manage`, as today for the
  from name and reply-to).
- **One domain per workspace.** The workspace enters a domain it controls
  (`riverside-office.ca`, or a subdomain such as `news.riverside-office.ca`)
  and the part before the @ (`news`, `info`). Changing the local part
  needs no new DNS; changing the domain is removing it and adding another.
- **The records to add.** Writ creates the SES identity (below) and shows:
  - three DKIM CNAME records (Easy DKIM, RSA 2048);
  - for a custom MAIL FROM domain, `bounce.<domain>`: an MX record and an
    SPF TXT record (`v=spf1 include:amazonses.com ~all`);
  - the domain's DMARC record as Writ finds it in DNS, with a suggested
    `v=DMARC1; p=none` when there is none.
  Each record has a copy button; the page says which are found.
- **Verified** when SES reports DKIM as successful. The MAIL FROM records
  are recommended but not required: without them SES uses its own MAIL
  FROM (`MailFromBehaviorOnMxFailure: USE_DEFAULT_VALUE`), SPF does not
  align, and DKIM alone passes DMARC.
- **Pending for 72 hours**, as SES's own DKIM check is. After that the
  domain is marked failed and the workspace can try again.
- **Audited:** `sending_domain.added`, `.verified`, `.failed`, `.broken`
  (verified, then the records went), and `.removed`.

## SES identities

- **The worker makes them, not the API.** The AWS SDK stays in the worker
  (decision 0028). Adding a domain stores it and queues a job that calls
  `CreateEmailIdentity` (Easy DKIM, RSA 2048, tagged
  `writ-environment=<env>` and `writ-workspace=<tenant id>`), then
  `PutEmailIdentityMailFromAttributes` and
  `PutEmailIdentityConfigurationSetAttributes` (the environment's
  configuration set, so events still come back). The page shows
  "preparing" until the job has the DKIM tokens, a few seconds.
- **Checked by a job.** Every 15 minutes for pending domains and every 6
  hours for verified ones, `GetEmailIdentity` reads DKIM and MAIL FROM
  status. A verified domain whose DKIM fails is marked broken: mail goes
  from Writ's address again, and the owners and admins get one email
  from Writ (as the reconnect notice in 0086).
- **Removed** with `DeleteEmailIdentity` when the workspace removes the
  domain, when a pending one expires, and when the workspace is deleted
  or closed. The row is kept, marked deleted, and the purge removes it
  after 30 days.
- **IAM (the worker's task role), narrowed by tags,** as the service
  authorization reference allows (checked 2026-12-17):
  - `ses:CreateEmailIdentity` and `ses:TagResource` on `identity/*`, only
    with `aws:RequestTag/writ-environment` equal to the environment and
    `aws:TagKeys` within `writ-environment`, `writ-workspace`;
  - `ses:GetEmailIdentity`, `ses:DeleteEmailIdentity`,
    `ses:PutEmailIdentityMailFromAttributes` and
    `ses:PutEmailIdentityConfigurationSetAttributes` on `identity/*`,
    only with `aws:ResourceTag/writ-environment` equal to the
    environment;
  - `ses:SendEmail` and `ses:SendRawEmail` on those identities with the
    same resource tag and the environment's configuration set, besides
    the platform address as today.

  So staging's worker cannot touch production's identities or Writ's
  own domains, which carry no such tag. Staging and production share one
  AWS account, so a domain can be verified in only one of them.
- **Stand-in** for development and tests, behind a Go interface like
  `messaging.Sender`: with `MAIL_DIR`, a domain is "verified" a minute
  after it is added, with made-up DKIM tokens.

## One workspace per domain

Workspaces may be opponents, so a domain is never shared and claims must
not leak:

- A domain (lower-cased, without a trailing dot) is unique among live
  rows across all workspaces (a unique index, which row-level security
  does not hide). A second workspace adding it gets `409
  domain_unavailable`, the same answer as for a domain SES already has
  (another environment, or Writ's own), never saying who has it.
- A claim nobody verifies lapses after 72 hours, so a workspace cannot
  hold a domain it does not control. Verifying needs the DKIM records,
  which only the domain's owner can add.
- Platform admins can release a domain (the admin panel, audited in the
  workspace), for a dispute.
- Writ's own domains (`MAIL_FROM`'s and the web app's) are refused.

## DMARC, and what Writ shows

With DKIM verified on the domain, SES's mail is signed `d=<domain>` and
passes DMARC whatever the domain's policy (`p=reject` included), since
DKIM aligns. So:

- Writ never sends from the domain unless DKIM is verified: that is the
  case where DMARC would fail it.
- The page shows the domain's DMARC policy (read from DNS by the worker,
  as `_dmarc.<domain>` TXT), with a note: none is fine to start; `p=none`
  is suggested so the domain owner gets reports; `quarantine` or
  `reject` work once DKIM is verified.
- If DKIM later fails, mail is already back on Writ's address before
  anything is refused (the 6-hourly check, and SES's own failure).

## Reply-to

The reply-to stays whatever the workspace set in its mail settings, on
any domain: offices want replies in the inbox they already read, and
reply-to has no part in DMARC. The page suggests an address at the
domain when the reply-to is at Writ's domain or empty.

## What does not change

- Bounces, complaints, suppression, consent and unsubscribe work as
  today (decisions 0022, 0028): messages keep the configuration set and
  their tags, so events find their tenant and recipient.
- The daily trial limit and the first-large-mailing review (decision
  0067) apply the same.
- Click tracking (decision 0044) uses SES's tracking domain, unchanged.

## Order of the work

1. This note, approved.
2. Spec, table `sending_domains`, the API (add, read, remove; owners and
   admins), the worker's SES calls behind an interface with its stand-in,
   the checking job, and choosing the From address where workspace email
   is built.
3. Settings → Sending domain in English and French.
4. Terraform: the worker's tag-scoped SES permissions; the staging
   runbook; checking with a real domain on staging.

## Before launch

- Check on staging with a real domain: verify, send a mailing, break a
  DKIM record and see the fallback and the notice, remove it.
- Decide whether the platform admins' release needs more than an audit
  entry (a note to the workspace that loses it).

## As built

Built in issue #233, as above, with these differences and details:

- **Where.** The page is Email -> Sending domain
  (`/app/email/sending-domain`), beside the mail settings it goes with,
  not under Settings. Staff see it read-only; owners and admins change
  it. The notice to owners and admins links there.
- **API.** `GET`, `POST`, `PATCH` (the part before the @) and `DELETE`
  `/v1/tenants/{tenant_id}/sending-domain`. `409 domain_unavailable` for
  a domain another workspace holds or Writ's own (MAIL_FROM's, WEB_URL's
  host, the inbound mail domain, and any domain above or below them);
  `409 conflict` when the workspace has one. Removing works in a
  read-only workspace.
- **Off unless switched on.** `SENDING_DOMAINS` on the API and the
  worker (Terraform `mail.workspace_domains`, which also adds the SES
  permissions). Without it, `available` is false and adding is `503
  provider_not_configured`. With `MAIL_DIR`, the worker's stand-in
  verifies a domain a minute after it is made.
- **Table** `sending_domains` (tenant-scoped, forced row-level
  security). Two unique indexes over every workspace: one live domain
  per workspace, and a live domain that has not failed in one workspace
  only. `identity_made` says Writ made the SES identity and so deletes
  it; an identity SES already had is left alone.
- **Jobs.** `sending_domain.prepare` (eight tries, then failed
  `rejected`), `sending_domain.delete`, the periodic
  `sending_domain.scan` (every 15 minutes; it reads due domains in every
  workspace through `sending_domains_due`, ids only), and
  `sending_domain.broken_notice` (each owner and admin with a verified
  address, once per break, as an automatic send of kind
  `sending_domain`). A domain removed while its identity is being made
  has it deleted again. DMARC is read from `_dmarc.<domain>`, then from
  the last two labels' (right for `.ca` names), and only shown.
- **Verified** means SES's DKIM status is `SUCCESS`; broken means it is
  `FAILED` (a temporary failure is not). An identity SES no longer has
  makes the domain failed `rejected`.
- **From.** `messaging.Settings.SendFrom` carries the verified address
  wherever the tenant's own email is built: mailings and their tests,
  automatic emails to people, and the notices other modules send
  (signup forms, petitions, shifts, events). The name and reply-to are
  unchanged.
- **IAM** (`infra/modules/environment/mail.tf`). Sending from the
  platform address keeps its `ses:FromAddress` condition; the
  configuration set is now its own statement. With `workspace_domains`:
  `ses:CreateEmailIdentity` and `ses:TagResource` on `identity/*` only
  with `aws:RequestTag/writ-environment` equal to the environment, tag
  keys `writ-environment` and `writ-workspace` only, and **no
  `writ-environment` tag on the identity yet**, so no worker can re-tag
  another environment's identity to take it over; and reading, deleting,
  setting up and sending from `identity/*` only with
  `aws:ResourceTag/writ-environment` equal to the environment. Writ's
  own identities are made by hand without tags, so the runbook tags them
  `writ-environment = platform` before this is turned on.
- **Not built.** A platform admin's release of a domain (before-launch
  item). Workspaces cannot be deleted yet, so nothing deletes an
  identity for that.
- **Not checked** against real SES or IAM: the tag conditions (in
  particular whether SES checks `ses:TagResource` when tags are given to
  `CreateEmailIdentity`, and whether it answers `AlreadyExists` or
  `AccessDenied` for another environment's identity), and a real
  domain. Plan-tested only; see docs/before-launch.md.
