# 0022: Mailings, unsubscribe, bounces and complaints

Date: 2026-12-02

Email from a tenant to its people, the roadmap's weeks 8–10, built
without a mail provider: Amazon SES details are not in yet, so a stand-in
writes each message to a file. Built while the user was away; review it.

## What a mailing is

- **Module `messaging`**, owning `mail_settings`, `mailings`,
  `mailing_recipients` and `email_suppressions` (migration 00024), all
  tenant-scoped under forced row-level security.
- **Mail settings** per tenant: the name the email is from, the address
  replies go to, and a postal address. Nothing is sent until they are set.
  Every message is sent from the platform's own address (`MAIL_FROM`)
  with the tenant's name, so one verified domain serves every tenant;
  replies go to the tenant.
- **A mailing** has a name the team sees, an English version, a French
  version, or both (subject and plain-text body; blank lines make
  paragraphs and web addresses become links), and an audience: one list,
  or everyone. Drafts change freely; sending happens once, and a sent
  mailing never changes and is never deleted.
- **Who may:** owners and admins set the settings, send and cancel; staff
  write drafts and send themselves tests; volunteers see none of it
  (`mail_settings.manage`, `mailing.send`, `mailing.write`).

## Who gets it

The audience is fixed when the mailing is sent, by the same query as
lists and `/people`, and copied into `mailing_recipients`:

- people not deleted, with at least one address; the first is used;
- **not opted out** of email, ever;
- **opted in**, unless the mailing says otherwise (`require_opt_in`,
  default true). Turning it off reaches everyone who has not opted out:
  for messages CASL does not cover. Which messages those are, for each
  tenant kind, is a lawyer's question (docs/before-launch.md);
- not at an address that has bounced or complained in this tenant.

Each person gets their own language's version; a person whose language is
unknown gets both, English first, when both were written. Writ's own
words (who sent it, the postal address, how to unsubscribe) are in the
same languages. A mailing with no one to send to is refused
(`409 no_recipients`) and stays a draft. Before sending, the team can
count who a draft would reach, by the same rules (decision 0031).

## Sending

- **A River job per mailing**, enqueued in the same transaction that
  starts it. The worker takes 50 recipients at a time, makes each one's
  unsubscribe token, and hands each message to the `Sender` interface,
  recording the result as it comes.
- **At most once.** A recipient is marked as being sent to before the
  message goes. If a worker stops part-way, the ones it had taken are
  marked failed, not sent again: a missing message is better than a
  doubled one.
- **A provider that is down** delays the mailing: the rest go back in the
  queue and the job is tried again, up to 25 times over about three
  weeks. A
  message the provider refuses for good is marked failed.
- **Before each batch** the worker checks that the person who sent it is
  still an owner or admin; if not, the rest is cancelled.
- **Cancel** stops whatever has not gone yet.
- **The API refuses to send (`503`) when `MAIL_FROM` is not set**, so a
  mailing never waits silently on a server that cannot send.
- **A test** goes to the caller's own verified address, in every language
  written, marked `[Test]` / `[Essai]`, with an unsubscribe link that does
  nothing.

## Unsubscribing

- **A token per recipient**, 32 random bytes made when the message is
  sent; only its hash is stored.
- **The footer links to the web app** (`/{locale}/unsubscribe?token=…`).
  That page must read the link with `GET /v1/unsubscribe` and unsubscribe
  with `POST` only when the person presses a button: mail scanners open
  links, so a `GET` never changes anything.
- **One-click unsubscribe (RFC 8058):** every message carries
  `List-Unsubscribe` pointing at `POST /v1/unsubscribe?token=…` on the API,
  and `List-Unsubscribe-Post`. Large mail providers require it.
- **Public, and narrow.** The token is in a query parameter because public
  operations are matched by exact path; the access log records only the
  route, never the query. The tenant is unknown until the token is found,
  so `find_unsubscribe`, a SECURITY DEFINER function like
  `provision_user`, finds exactly one token's recipient across tenants and
  returns two ids; the rest happens inside that tenant. The page is told
  who sent the email and in which language, never who the person is.
  Requests without a token are rate limited per address (decision 0021).
- **Unsubscribing withdraws consent to email** in that tenant
  (`unsubscribe_link`), following a merge to the person who remains, and
  is recorded once however often the link is followed.

## What the provider reports

`messaging.ApplyEvents` records delivery, permanent bounces, complaints,
opens and clicks against the recipient named in the message's tags (the
first of each kind is kept). A permanent bounce or a complaint stops all
email to that address in the tenant: `email_suppressions` keeps a hash of
the tenant and the address, not the address. A complaint also withdraws
consent to email (`spam_complaint`, a new consent source). The worker
calls `ApplyEvents` with SES's events (decision 0028).

Opens and clicks are counted only if the provider reports them. Writ adds
no tracking pixel and rewrites no links; turning tracking on is a privacy
decision (docs/before-launch.md).

## The stand-in

`FileSender` writes each message, exactly as it would be sent, to
`MAIL_DIR` as an `.eml` file, for development only. The worker needs
`MAIL_FROM`, `MAIL_DIR`, `PUBLIC_API_URL` and `WEB_URL`; without
`MAIL_FROM` it has no mailer and mail jobs wait. The SES sender
implements the same interface (decision 0028); the tests use an
in-memory one.

## Privacy and deletion

`mailing_recipients` keeps the address each message went to, so that a
bounce or complaint can be matched to it. Erasing a person, or the
retention purge of a deleted person, removes their recipient rows
(decision 0021); the mailing and its counts stay. How long addresses stay
on old mailings otherwise is not decided yet.

## Not done

- Amazon SES as the sender, and SES's events (through SNS and SQS) into
  `ApplyEvents`: built in decision 0028; the AWS side waits for the
  account.
- The web app's mailing screens and the unsubscribe page.
- Invitation emails (decision 0010): the sending path now exists; the
  invitation token would be made when the email is sent.
- Reusable templates, images, attachments, scheduled sends, and per-tenant
  sending limits.
  (Templates since decision 0050, scheduled sends since decision 0058.)
