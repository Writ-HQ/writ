# 0024: The social inbox: Facebook Pages and Instagram messages

Date: 2026-12-02

The roadmap's "Facebook and Instagram unified inbox matched to contacts"
(weeks 11–15), built before Writ has a Meta app, against a stand-in, as
email was built before SES (decision 0022). Built while the user was
away; review it.

## What there is

- **Module `social`**, owning `social_accounts`, `social_threads` and
  `social_messages` (migration 00026), all tenant-scoped under forced
  row-level security, with no DELETE for the application.
- **An account** is a Facebook Page or an Instagram professional account.
  An owner or admin connects them (`social.manage`) by signing in with
  Meta in the web app, which sends Writ the code Meta gives it; Writ
  exchanges it for every Page the person allowed, with its Instagram
  account, and connects them all. Disconnecting forgets the token and
  stops taking messages; the conversations stay. Connecting it again
  reuses the row, so they carry on.
- **A conversation** is one person on one account. Meta identifies the
  person by an id that is different on every Page, so a conversation
  is not a person: the team links it to one of the tenant's people by
  hand (`inbox.reply`). Merging two people moves the link
  (`MovePersonThreads`, a merge hook). Matching automatically is not
  possible from what Meta gives (a name, no email or phone); suggestions
  by name can come later. A conversation is open or done, read or
  unread; a new message opens it again and marks it unread.
- **Who may:** owners, admins and staff see the accounts and the inbox,
  reply, and triage (`inbox.read`, `inbox.reply`); owners and admins
  connect, disconnect and delete conversations (`social.manage`);
  volunteers see none of it.

## One account, one tenant

A partial unique index allows each account to be connected to one tenant
at a time, across tenants: a second tenant trying is told the account is
taken (and nothing about by whom). This is what keeps an office's Page
out of a campaign's inbox (decision 0008): messages to an MP's office
Page go to the office only. When the office disconnects it, a campaign may
connect it, and starts with no conversations: what the office received
stays the office's.

## Messages come by webhook

`POST /v1/webhooks/meta` is public. Meta signs each body with the app's
secret (`X-Hub-Signature-256`, HMAC-SHA256); anything not signed is
refused (`403`). The HTTP server keeps the body as it arrived for the
check (1 MB at most). Meta sends from many addresses in bursts, so the
webhook is not rate limited per address; the signature is checked before
anything else is done. `GET` answers Meta's set-up check with
`META_VERIFY_TOKEN`.

A message names an account and nothing else, so the tenant is found the
way unsubscribe finds it (decision 0022): a SECURITY DEFINER function,
`find_social_account`, looks up exactly one connected account and returns
two ids; everything else happens inside that tenant
(`database.WithSystem`). Messages for accounts no tenant has connected
are dropped.

Recording is idempotent: Meta sends a message again when unsure, and each
is kept once (unique on Meta's message id). Writ keeps the text and the
kinds of attachments, not the files. Echoes (what the Page sent) are kept
as outbound messages: one of a reply sent through Writ is matched to it,
one sent from Meta's own tools is added. A message the person takes back
on Instagram is cleared. A new conversation starts a background job that
asks Meta for the person's name.

## Replies

Meta allows replies only within 24 hours of the person's last message.
Writ refuses one later (`409 reply_window_closed`, and `reply_until` on
the conversation says when), and so does the worker, which checks again.
A reply is queued in the same transaction as the request (`202`), audited,
and sent by a River job at most once: one a worker started and did not
finish is marked failed (`unknown`), not sent twice. Plain text, up to
1,000 characters (Instagram's limit).

## Tokens

Page access tokens act as the Page, so they are sealed in the database
with AES-256-GCM under `SOCIAL_TOKEN_KEY`, bound to the tenant, platform
and account (a token copied to another row does not open). The API seals
them when connecting; the worker opens them to send. A copy of the
database alone is not enough to post as anyone's Page. The key comes from
Secrets Manager in deployed environments. Rotating it is not built.

## The stand-in

`social.Meta` is Writ's interface to Meta's Graph API. Until Writ's Meta
app exists, `StandIn` (turned on by `SOCIAL_DIR`) implements it: any code
connects a made-up Page and Instagram account derived from the code, and
replies are written to files. The real client goes behind the same
interface (docs/before-launch.md). Connecting calls Meta during the
request, outside any transaction, as the person is waiting for it; every
other call to Meta is a job.

## Privacy and deletion

Messages are personal data, and some will be about the people writing
(health, immigration, money: the reasons people write to an office).

- Erasing a person (decision 0021) removes the conversations linked to
  them, with their messages; so does purging a deleted person.
- Deleting a conversation (`DELETE`, owners and admins) is for a person
  who asks to be forgotten and is not among the tenant's people. It
  cannot be restored, so the next daily `purge retention` removes it.
- No message text is logged. Connecting, disconnecting, replying,
  linking and deleting are audited, with ids and the platform only.

## Not done

- The real Graph API client, Meta's App Review and Business Verification
  (docs/before-launch.md).
- The inbox screens in the web app, and the "connect with Meta" page.
- Other platforms. (Comments on posts came later: decision 0035.)
- A retention period for conversations not linked to anyone.
- Meta's `human_agent` tag (7 days to reply), which needs Meta's approval.
- Rotating `SOCIAL_TOKEN_KEY`.

## Later: account names and unread (2026-12-03)

- Every conversation carries `account_name`, the Page's or Instagram
  account's name as it was when last connected, so screens no longer
  look it up in the list of accounts.
- `GET .../social-threads?unread=true` (or `false`) filters by read
  state, alongside the other filters.
- `GET /v1/tenants/{tenant_id}/inbox-summary` returns `{unread}`: open
  conversations that are unread (a new message reopens a conversation and
  marks it unread; a reply or opening it marks it read). It needs
  inbox.read. The web app shows it beside Inbox in the sidebar, as 99+
  past 99, and shows nothing if the count cannot be read. It is read
  when a page loads and after each change in the inbox; it does not
  update on its own while a page is open.

## Update 2026-12-03

- The unread count covers only conversations on accounts that are still
  connected. A conversation on a disconnected Page or Instagram account
  cannot be replied to, so counting it would ask for replies nobody can
  send. Those conversations stay in the inbox as they were (listed,
  readable, unread if they were, and found by `?unread=true`); only the
  number beside Inbox leaves them out. A partial index of open, unread,
  undeleted conversations (migration 00033) keeps the count cheap, since
  the web app reads it on every page.
- The inbox's cursor now carries the last conversation's
  `last_message_at` with its id (still opaque, base64url, no personal
  data). A new message moves a conversation to the top, so a cursor that
  was only an id made the next page start from the conversation's new
  place and repeat the inbox. The next page now starts where the last
  one ended. Cursors given before this change, and any naming no
  conversation of the tenant (another tenant's included), are refused
  with 400 `invalid_cursor`; a deleted conversation's cursor still works.
  A message's cursor stays an id, since when a message was sent never
  changes, but it must name a message of the same conversation.

## Later: comments (2026-12-04)

Comments on the Pages' and Instagram accounts' posts are in the inbox too:
see decision 0035. A thread now has a `kind` (`messages` or `comments`);
everything above about conversations holds for them, and the summary's
`unread` counts both.
