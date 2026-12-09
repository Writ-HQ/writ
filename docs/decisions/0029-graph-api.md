# 0029: The Graph API client for Meta

Date: 2026-12-03

The real implementation of `social.Meta` (decisions 0024 and 0025),
replacing the stand-in outside development. Written before Writ has a
Meta app: nothing here has run against Meta. It was written from Meta's
documentation and tested against a fake Graph API.

## What there is

- **`social.Graph`** (api/internal/social/graph.go) implements every
  method of `social.Meta` over `net/http` (30-second timeout, plus each
  caller's deadline). It uses Facebook Login's tokens: Pages, and the
  Instagram professional accounts linked to them. It does not use
  Instagram Login, and nothing here touches WhatsApp.
- **Connect.** The code from Facebook Login is exchanged, with the same
  `redirect_uri` the login dialog used, for a user token
  (`GET /oauth/access_token`), that for a long-lived user token
  (`grant_type=fb_exchange_token`), and that for the Pages the person
  allowed (`GET /me/accounts` with
  `fields=id,name,access_token,instagram_business_account{id,username,name}`,
  up to 1,000 Pages). Page tokens from a long-lived user token do not
  expire. The user tokens are not kept. Each Page is subscribed to the
  app's webhook (`POST /{page-id}/subscribed_apps`,
  `subscribed_fields=messages,message_echoes,standby`) with its Page
  token. A Page the person has no token for is left out. If a Page cannot
  be subscribed, connecting fails, so a Page is never connected and
  silent.
- **An Instagram account** uses its Page's token, and its messages come
  through its Page's subscription. So `social_accounts.linked_page_id`
  (migration 00028) records an Instagram account's Page.
- **Disconnect** queues a job (`social.unsubscribe`, tenant and account
  ids only) that unsubscribes the Page (`DELETE
  /{page-id}/subscribed_apps` with the app token), but only when no tenant
  has the Page, or an Instagram account linked to it, connected. That is
  asked across tenants through `social_page_in_use`, a SECURITY DEFINER
  function in the manner of `find_social_account`: it answers yes or no.
  A Page connected again in the seconds between that check and Meta's
  answer may be left unsubscribed until it is connected again; this is
  accepted.
- **Send.** Messenger: `POST /{page-id}/messages` with
  `messaging_type=RESPONSE`. Instagram: `POST /me/messages` with the Page
  token. Both return Meta's `message_id`.
- **Profile.** Messenger: `GET /{psid}?fields=name`. Instagram:
  `GET /{igsid}?fields=name,username` (the name, or else the username).
  An empty answer is no name.
- **Publish.** `POST /{page-id}/feed` with `message` and, if any, `link`.
- **appsecret_proof** (HMAC-SHA256 of the token with the app secret, in
  hex) goes with every call that carries a token, so the app can turn on
  "Require App Secret". Tokens go in form bodies for POSTs and in the
  query for GETs and DELETEs; an error never repeats the address, a token,
  the app secret, a message, a post or a name: only what was being done,
  the HTTP status, Meta's code, subcode and trace id.

## Graph API version

`v27.0` (released 2026-11-04, the latest), the default of
`META_GRAPH_VERSION`. Meta keeps a version about two years. Moving on is a
config change after reading Meta's changelog; the web app's login dialog
is unversioned and follows the app's default.

## Errors

Meta's answers map to what the module already does with the stand-in, so
callers behave the same:

| Meta says | Category | What happens |
|---|---|---|
| code 190 or 102, or subcode 458, 459, 460, 463, 464, 467, 492 | `ErrRejected` and `ErrNeedsReconnect` | Connect: 422 (sign in again). Reply or post: failed `rejected`, and a warning is logged that the account must be connected again. |
| code 10, subcode 2018278 (Messenger) or 2534022 (Instagram) | `ErrRejected` and `ErrWindowClosed` | Reply: failed `window_closed`, as when Writ's own check refuses it. |
| codes 4, 17, 32, 341, 613, 80000–80014, or HTTP 429 | `ErrThrottled` | Nothing was done: the reply or post is put back (queued, scheduled) and River tries again later; on the last attempt it fails `rejected`. Connect: 503. Names: tried again. |
| codes 1, 2, `is_transient`, HTTP 5xx, no answer | unknown | Reply or post: failed `unknown`, never sent twice. Connect: 503. Names: tried again. |
| any other 4xx (permission missing: 10, 200–299; person unavailable: 551; duplicate post: 506; no profile: 2018218; bad code: 100) | `ErrRejected` | Connect: 422. Reply or post: failed `rejected`. Names: given up. Unsubscribe: given up. |

**Accounts that need connecting again.** When a reply, a post or a
name lookup gets `ErrNeedsReconnect`, the worker sets the account's
`needs_reconnect_since` (migration 00036), keeping the first time, and
records `social_account.needs_reconnect` (as the system) once. The reply
or post still fails `rejected`. The account list returns the field;
connecting the account again, or disconnecting it, clears it. The web app
names the accounts above the inbox and the posts (only Facebook Pages
there), with a link to connect again for owners and admins and "ask an
owner or admin" for staff, and marks them on the accounts page. Nothing
is refused in advance: a reply to a marked account is still tried, since
Meta is the one that knows whether the token works.

**Update 2026-12-04.** A worker now carries the account's `connected_at`
from when it read the token, and marks only if it still matches: a call
that read the old token and failed after an owner connected the account
again no longer marks the new connection. A reply or post that goes
through clears the mark. An Instagram account uses its Page's token
(`Graph.Connect` gives it the Page's), so the Page and the Instagram
accounts linked to it that were connected with that token (same tenant,
same `connected_at`) are marked and cleared together, each mark audited;
connecting again clears both, since one connect reconnects both. Posts
already queued or scheduled on a marked account are still tried and fail
`rejected`, and connecting again does not queue them again; the notice
says so, and whether to hold and requeue them is in before-launch. The
notice also shows beside a conversation's reply box, for its account.

## The webhook

Checked against Meta's current webhook payloads: the verification
challenge (`hub.mode=subscribe`, `hub.verify_token`, `hub.challenge`
echoed as text), `X-Hub-Signature-256` over the body exactly as received
(Meta escapes non-ASCII characters before signing), Page messaging
(`object: page`, `entry[].id` the Page) and Instagram messaging
(`object: instagram`, `entry[].id` the Instagram professional account).
One fix: messages in conversations another app is answering under Meta's
conversation routing arrive under `standby`, not `messaging`; they were
dropped, and are now recorded, and Pages are subscribed to `standby`.
Deliveries, reads, reactions and other events are ignored. End-to-end
tests post realistic bodies for both platforms (fictional people).

## Configuration

API and worker:

- `META_APP_ID`: the Meta app's id. Turns on the Graph API client. Must
  be the same id as the web app's `META_APP_ID`, whose login dialog makes
  the code the API exchanges.
- `META_APP_SECRET`: the app secret (webhook signatures,
  `appsecret_proof`, the code exchange, the app token). Secret.
- `META_VERIFY_TOKEN`: what the app's webhook settings are given (API
  only, 16 characters or more). Secret.
- `SOCIAL_TOKEN_KEY`: seals Page tokens (unchanged). Secret.
- `META_GRAPH_VERSION`: optional, default `v27.0`.
- `SOCIAL_DIR`: the stand-in, for development. Setting both it and
  `META_APP_ID` is refused, and so is `META_APP_ID` without the secret,
  the verify token or the token key: the API and the worker do not start
  half set up.

## Permissions

What the client needs, and what the web app asks for (`META_SCOPES` in
web/src/lib/inbox/inbox.ts, now pinned by a test):

- `pages_show_list`: list the Pages (`/me/accounts`).
- `pages_manage_metadata`: subscribe a Page to the webhook.
- `pages_messaging`: Messenger messages and names.
- `instagram_basic`, `instagram_manage_messages`: the linked Instagram
  account, its messages and names.
- `pages_read_engagement`: read the Page and Instagram users' profiles,
  and publishing (Meta lists it with `pages_manage_posts`).
- `pages_manage_posts`: publish posts (decision 0025).
- `business_management`: Pages owned by a business portfolio.

The web app's list lacked `pages_manage_posts` and `pages_read_engagement`
(publishing would have been refused); this change adds them. Profile names
on Messenger also need the "Business Asset User Profile Access" feature.

## What a person must do at Meta

1. Create a Business-type app in Meta for Developers, owned by Writ's
   business portfolio, and add Facebook Login for Business, Messenger and
   Instagram (API setup with Facebook Login).
2. Complete Business Verification for the portfolio.
3. Facebook Login settings: valid OAuth redirect URIs
   `<APP_URL>/en/app/inbox/connect` and `<APP_URL>/fr/app/inbox/connect`
   for each environment.
4. Webhooks: callback `<PUBLIC_API_URL>/v1/webhooks/meta` with
   `META_VERIFY_TOKEN`; for the Page object choose `messages`,
   `message_echoes`, `standby` and `feed`; for the Instagram object
   choose `messages` and `comments` (`feed` and `comments` since
   decision 0035).
5. Turn on "Require App Secret" in the app's advanced settings.
6. App Review, with screencasts, for Advanced Access to every permission
   above, and the Business Asset User Profile Access feature. Until then
   only people with a role on the app can be messaged or connect.
7. Publish the app (Live): Meta sends webhooks only to a published app.
8. Put `META_APP_ID`, `META_APP_SECRET`, `META_VERIFY_TOKEN` and
   `SOCIAL_TOKEN_KEY` in Secrets Manager for the API and the worker, and
   `META_APP_ID` in the web app; then connect a test Page and run it end
   to end on staging.

## Sources

Read on 2026-12-03 at developers.facebook.com: Graph API changelog
(versions); Facebook Login manual flow (code exchange); long-lived access
tokens; Page reference (`instagram_business_account`); Page
`subscribed_apps` reference; Messenger Platform webhooks; Messenger
Platform error codes; Messenger user profile; Instagram messaging (send a
message, webhooks, user profile); Instagram Platform webhook setup; Pages
API posts; Graph API error handling; rate limiting; securing requests
(`appsecret_proof`).

## Update 2026-12-04: comments

Decision 0035 adds comments: Pages are subscribed to `feed` as well
(`subscribed_fields=messages,message_echoes,standby,feed`), the client
replies to, hides and deletes comments (`ReplyComment`, `HideComment`,
`DeleteComment`), and `social.Permissions` and the web app's
`META_SCOPES` add `pages_read_user_content`, `pages_manage_engagement`
and `instagram_manage_comments`. Pages connected before this must be
connected again to be subscribed to `feed` and to grant the new
permissions.

## Update 2026-12-09: history and the first real test

Decision 0039 adds `Conversations` and `ConversationMessages`, which
import a Page's earlier Messenger conversations when it is connected.
docs/runbooks/meta-facebook-test.md is the first test against the real
Graph API: the product owner's own Page, an app in Development mode, and
a tunnel to a local API. Step 7 above ("only published apps get
webhooks") is one of the things it checks. Meta's Messenger
documentation says Standard Access receives notifications from people
with a role on the app.
