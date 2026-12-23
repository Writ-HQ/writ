# Testing the real Meta integration with your own Facebook Page

This runbook connects Writ, running on your computer, to **Meta's real
Graph API**. You use a Meta app in Development mode and a Facebook Page
you manage. It is the first time Writ's Meta code (decisions 0024, 0025,
0029, 0035 and 0039) runs against Meta itself. Until now it has only run
against a stand-in.

Scope: Facebook Page messages, comments and posts only. Instagram comes
later, because Meta lets only apps of a verified business read Instagram
conversations. Writ does not connect to WhatsApp.

## Results so far (staging, 2026-12-19)

This runbook was first run on **staging**, not a local Writ, with
Writ's real Meta app (Development mode) and a test Page. A local run
needs a tunnel for the webhook. Staging already has a public address,
and its Meta settings are in runbooks/staging.md ("Turning on Meta and
webhooks"). The steps below still describe a local run. On staging,
the callback is `https://api.staging.writhq.ca/v1/webhooks/meta` and
the redirect URIs are `https://www.writhq.ca/{en,fr}/app/inbox/connect`.

| Check | Result |
|---|---|
| Webhook verification (step 4) | Pass |
| Meta's dashboard test notification, signature checked (8.6) | Pass |
| Login dialog with `scope`, no `config_id` needed (steps 1 and 7) | Pass |
| Connecting a Page; Writ subscribes it (step 7) | Pass |
| History import, with names, order and the 24-hour rule (8.1) | Pass |
| A reply from Writ arrives in Messenger (8.3) | Pass |
| A scheduled post publishes after approval (8.5) | Pass |
| A message arrives live (8.2) | Not yet: needs the app Live (below) |
| Comments arrive (8.4) | Not yet: needs the app Live |
| Graph message id equals the webhook's `mid` (8.1) | Not yet: needs a live message |

What the run found:

- **An unpublished app gets no real webhooks.** Meta's dashboard says
  so on the Webhooks page: an app in Development mode receives only
  the test notifications sent from the dashboard, even for people with
  a role on the app. This settles the question in 8.2 the way decision
  0029 assumed. To test live messages and comments, switch the app to
  **Live** after filling in **App settings → Basic** (icon, privacy
  policy, terms, data deletion instructions, category, contact email).
  Without App Review, a Live app still has only Standard Access, so it
  works only for people with a role on the app.
- **Meta refuses `localhost` redirect URIs.** Typing
  `http://localhost:3000/...` into Valid OAuth Redirect URIs is refused;
  Meta allows `localhost` redirects automatically while the app is in
  Development mode. List only public addresses there (step 4).
- **A Page with no Instagram account can get stuck.** Writ asks for the
  Instagram permissions too, so Facebook's dialog shows an Instagram
  step. If the person has no Instagram account and picks "only current
  Instagram accounts", **Continue** stays greyed out. Picking "all
  current and future Instagram accounts" gets past it. Since decision
  0099, **Connect a Facebook Page** does not ask about Instagram.
- **Meta's test users cannot be created** for this app. A real second
  Facebook account with the Tester role worked instead.

Plan an afternoon for it. Write down what you see at each **Check**
step, whether it passes or fails, and put the notes in the pull request
or an issue. Several steps confirm things that Meta's documentation does
not state clearly. Those steps are marked **Unconfirmed**.

Ground rules:

- **Secrets stay on your computer.** The app secret, the verify token
  and the token key go in `.env` and `web/.env.local` only. Both files
  are ignored by git. Never paste them into chat, an issue, a pull
  request or a screenshot.
- **Use fictional content only.** The test Page, its posts and the test
  messages should be made up (for example "Example Community Office",
  "Is the office open on Friday?"). Do not message real constituents.
- **No App Review for this test.** Start in Development mode. Live
  messages and comments need the app switched to Live (8.2), which
  without App Review still works only for people with a role on the
  app. That is what keeps this test contained.

## What you need

- A Facebook account that will be the app's **admin** (yours).
- A **second Facebook account** that will message and comment on the
  Page: a colleague, or a test account you control. You will give it the
  **Tester** role on the app. Without a role, Meta does not deliver its
  messages to an app in Development mode.
- A Facebook **Page you manage** with full control. If you have none,
  create one for this test (step 2).
- Docker, Go and Node, as for normal Writ development, and Writ's local
  sign-in working (docs/runbooks/zitadel-local.md).
- `cloudflared` (Cloudflare's tunnel client), to give Meta a public
  HTTPS address for your local API. On macOS: `brew install cloudflared`.
  No Cloudflare account is needed for a quick tunnel.

## 1. Create the Meta app

1. Go to <https://developers.facebook.com/apps/> and choose **Create
   app**. Give it a name (for example "Writ local test"; it must not
   contain "Facebook" or "Meta") and your contact email.
2. **Use cases.** Meta's dashboard now creates apps from use cases, not
   app types. Choose the one for managing Pages ("Manage everything on
   your Page") and the one for Messenger. **Unconfirmed:** the exact use
   case names change over time. If the wizard offers **Other**, then the
   **Business** app type, that also works: decision 0029 was written for
   a Business-type app.
3. **Business portfolio.** For this test you can skip it, or choose your
   own. A verified business is needed only for Instagram and for going
   Live.
4. Finish the wizard and open the app's dashboard. Under **App settings
   → Basic**, note the **App ID**, a number. This is `META_APP_ID`.
   Click **Show** next to **App secret**. This is `META_APP_SECRET`.
   Copy it straight into `.env` (step 5), and nowhere else.
5. Make sure the app has these products or use cases:
   - **Facebook Login for Business**. The use case may add it for you.
     Otherwise use **Add product**.
   - **Messenger**, for Page messages and the webhook.
   - **Webhooks** (configured in step 4 below).
6. Check that the **App mode** switch at the top shows **Development**.
   Leave it there.

### App roles

**App roles → Roles**:

- You are the **Administrator**, because you created the app.
- **Add people → Tester**: add the second Facebook account. That person
  must accept the invitation, either at
  <https://developers.facebook.com/requests/> or in the notification
  Facebook sends them. **Check:** the Roles page lists them as a tester,
  not as "pending".

### Permissions in Development mode

Writ's login dialog asks for exactly the permissions in `META_SCOPES`
(web/src/lib/inbox/inbox.ts, pinned by a test to `social.Permissions`):
`pages_show_list`, `pages_manage_metadata`, `pages_messaging`,
`pages_read_engagement`, `pages_manage_posts`,
`pages_read_user_content`, `pages_manage_engagement`, `instagram_basic`,
`instagram_content_publish`, `instagram_manage_messages`,
`instagram_manage_comments` and `business_management`.

In Development mode, an app has **Standard Access** to every permission
for people with a role on the app. That is enough for this test, and
**no App Review is needed**. Real customers need Advanced Access, which
does need App Review (docs/before-launch.md). Under **App Review →
Permissions and features** (or the use case's **Customize** page), add
any listed permission the dashboard shows as not yet added. The
Instagram permissions may not be offered without a verified business.
That is fine for this test, which uses no Instagram account.

**The `scope` parameter (confirmed on staging, 2026-12-19: the dialog
accepted it).** Facebook Login for Business
recommends a *configuration* (`config_id`) instead of `scope`. Writ's
dialog still sends `scope` (web/src/lib/inbox/inbox.ts, `metaLoginUrl`).
Meta's documentation says `scope` "can still be included" for
configurations that use user access tokens. **Check (step 7):** the
dialog asks you to allow the Pages and permissions above. If instead it
errors or asks for no permissions, write that down. The fix is to create
a Login for Business configuration (token type **User access token**,
the same permissions) and change the web app to send its `config_id`.
That change is not part of this test.

## 2. A test Page

If you do not have a Page to test with: <https://www.facebook.com/pages/create>.
Give it a fictional name ("Example Community Office") and category, and
publish it. You (the app admin) need **full control** of the Page, which
the creator has. Write one fictional post on it, such as "Our office is
open Friday until 4 p.m.". Comments on it are tested later.

**Before connecting Writ, make some history.** From the tester account,
send the Page two or three Messenger messages ("Hello, is the office open
on Friday?"). Reply once from the Page, in Meta Business Suite's inbox
or in Messenger as the Page. Do this a day or more before the test if
you can, so that one conversation is older than 24 hours. These are what
Writ's history import (decision 0039) should bring in.

## 3. A public HTTPS address for your local API

Meta calls Writ's webhook from the internet, over HTTPS with a valid
certificate. Self-signed certificates are refused. The API listens on
port **8080** locally (`PORT`, default 8080).

```sh
cloudflared tunnel --url http://localhost:8080
```

It prints an address like `https://<random-words>.trycloudflare.com`.
Leave this terminal open: the address lasts as long as the tunnel runs,
and you get a new one each time you start it. If you restart the tunnel,
update the callback URL in step 4.

- **The webhook callback** is `<tunnel address>/v1/webhooks/meta`.
- **`PUBLIC_API_URL`** is not used for Meta: Writ never tells Meta its own
  address, because you type the callback into Meta's dashboard. Writ uses
  it only in email links. Leave it as it is
  (`http://localhost:8080`), or set it to the tunnel address. Neither
  matters here.
- **The web app does not need a tunnel.** Facebook Login sends your
  browser back to the redirect URI, and your browser can reach
  `localhost`. Meta allows `localhost` redirects automatically while the
  app is in Development mode (found 2026-12-19). It refuses them if you
  type them into the dashboard, so do not list them (step 4).

## 4. Configure the app at Meta

### Facebook Login for Business settings

**Facebook Login for Business → Settings** (or **Use cases → Customize →
Settings**):

- **Valid OAuth Redirect URIs**: for a local run, add nothing. Meta
  refuses `http://localhost:3000/...` here and allows it automatically
  in Development mode. For staging, add both of these exactly (Strict
  Mode requires an exact match):
  - `https://www.writhq.ca/en/app/inbox/connect`
  - `https://www.writhq.ca/fr/app/inbox/connect`

  These are `<APP_URL>/en/app/inbox/connect` and
  `<APP_URL>/fr/app/inbox/connect`.
- Leave **Client OAuth login** and **Web OAuth login** on.

### Webhooks

Start the API first (step 6), because Meta checks the callback while you
save it.

**Webhooks** (or **Messenger → Messenger API Settings → Configure
webhooks**), object **Page**:

- **Callback URL**: `<tunnel address>/v1/webhooks/meta`
- **Verify token**: the value of `META_VERIFY_TOKEN` from your `.env`.
- Click **Verify and save**. Meta sends
  `GET /v1/webhooks/meta?hub.mode=subscribe&hub.verify_token=…&hub.challenge=…`
  and Writ answers with the challenge. **Check:** Meta accepts it. If it
  does not, see Troubleshooting.
- **Subscribe to the fields** `messages`, `message_echoes`, `standby` and
  `feed`.

You do not need to subscribe the Page yourself. When you connect a Page,
Writ subscribes it to the app with the Page's token
(`POST /{page-id}/subscribed_apps` with those four fields; decision
0029).

Optional: **App settings → Advanced → Require App Secret** can be
turned on. Writ sends `appsecret_proof` with every call.

## 5. Local settings

Generate the two secrets that are yours to make:

```sh
openssl rand -base64 32   # SOCIAL_TOKEN_KEY: seals the Page tokens in the database
openssl rand -hex 24      # META_VERIFY_TOKEN: 48 characters (16 at least)
```

In **`.env`** at the repo root (read by `make run` and `make worker`,
which pass these through to the API and the worker):

```sh
META_APP_ID=<App ID from step 1>
META_APP_SECRET=<App secret from step 1>
META_VERIFY_TOKEN=<the hex value above>
SOCIAL_TOKEN_KEY=<the base64 value above>
# META_GRAPH_VERSION=v27.0   (the default)
# Not with META_APP_ID: the API refuses to start with both.
# SOCIAL_DIR=
ERASURE_KEY=<already set for normal development>
TENANT_SELF_SERVE=true       # lets you create a workspace locally
```

In **`web/.env.local`**:

```sh
META_APP_ID=<the same App ID>   # must equal the API's
# META_STAND_IN must be unset
APP_URL=http://localhost:3000
```

The API and the worker refuse to start with only some of `META_APP_ID`,
`META_APP_SECRET`, `META_VERIFY_TOKEN` and `SOCIAL_TOKEN_KEY` set. That
is deliberate.

## 6. Start Writ

In separate terminals, from the repo root:

```sh
make db-up && make migrate      # PostgreSQL, with migration 00043
make redis-up                   # optional, rate limiting
make zitadel-up                 # local sign-in (docs/runbooks/zitadel-local.md)
make run                        # the API on :8080
make worker                     # River jobs: replies, names, posts, the history import
npm --prefix web run dev        # the web app on :3000
cloudflared tunnel --url http://localhost:8080   # step 3
```

**Check:** `curl -s <tunnel address>/healthz` answers. Then go back to
step 4 and save the webhook.

Sign in at <http://localhost:3000/en/app>. Create a workspace (an
office) if you have none, then open **Inbox → Connected accounts**.

## 7. Connect the Page

As an owner or admin of the workspace:

1. **Inbox → Connected accounts → Connect a Facebook Page.**
2. Facebook's dialog opens. **Check:** it lists the permissions above
   and lets you choose Pages (the `scope` and localhost points in steps 1
   and 3). Choose **only the test Page** and allow everything. If it
   asks about Instagram accounts and you have none, choose **all current
   and future Instagram accounts**; with "only current", **Continue**
   stays greyed out.
3. You come back to Writ. **Check:** the Page is listed as connected. If
   the Page has a linked Instagram account, that is listed too. Ignore it
   for this test.
4. **Check:** the Page shows *Bringing in this Page's earlier Messenger
   conversations*. Reload after a minute. It should then show *Earlier
   Messenger conversations brought in: N conversations, M messages*.
   If it shows that the import failed, see Troubleshooting. The worker's
   log has the reason, with Meta's error code and trace id.
5. **Check (Meta):** in the Graph API Explorer
   (<https://developers.facebook.com/tools/explorer/>), choose your app,
   get a **Page access token** for the test Page, and run
   `GET /{page-id}/subscribed_apps`. Your app is listed with
   `messages`, `message_echoes`, `standby` and `feed`.

## 8. Checks

### 8.1 History was imported (decision 0039)

- **Check:** the Inbox shows the conversations from step 2, each with
  its most recent messages (at most 20). Messages from the tester show
  as theirs, and the Page's replies show as sent. The times match
  Messenger's.
- **Check the unread rule:** a conversation whose last message is from
  the tester and less than 24 hours old is **open and unread**, and the
  Inbox badge counts it. One that the Page answered last, or that is
  older than 24 hours, is **done and read**.
- **Check:** the person's name shows. The import takes it from the
  conversation's participants. If no name shows, the
  Business Asset User Profile Access point in before-launch applies.
- **Unconfirmed: the Graph message id equals the webhook's `mid`.**
  Writ avoids duplicates by matching the id Meta gives a message in the
  Graph API with the `mid` its webhook sends. Meta's documentation
  implies they are the same but does not say so. To check:
  1. From the tester, send one new message ("Test 1"). It arrives by
     webhook (8.2).
  2. Look at its id in Writ's database (local only):

     ```sh
     docker compose exec postgres psql -U postgres -d writ -c \
       "SELECT external_id, direction, occurred_at FROM social_messages ORDER BY occurred_at DESC LIMIT 3;"
     ```
  3. In the Graph API Explorer, with the Page token:
     `GET /{page-id}/conversations?platform=messenger&fields=id,updated_time` to
     find the conversation, then
     `GET /{conversation-id}?fields=messages.limit(3){id,created_time,message}`.
  4. **Check:** the newest message's `id` is exactly the `external_id`
     from step 2. If it is not, write down both shapes (not the text).
     The import would then duplicate messages already received by
     webhook. Do not connect more Pages until that is fixed.
- **Unconfirmed: field expansion.** The import asks for
  `messages.limit(20){id,created_time,from,to,message,attachments}` in
  one call per conversation. **Check:** step 3 above works in the
  Explorer with those fields. If Meta refuses it, the import falls back
  to one call per message, which is slower but still works.
- **Unconfirmed: `updated_time` and `created_time` shapes.** Writ reads
  both ISO 8601 (`2026-12-09T15:04:05+0000`) and Unix seconds. **Check:**
  note which one the Explorer shows.
- **Unconfirmed: attachments.** Send a picture and a voice message from
  the tester *before* connecting a second time (or note it for the next
  Page). Imported attachments are recorded as `image`, `video` or `file`
  only, so a voice message shows as a file. The webhook records `audio`.
  **Check** what the Explorer returns for each (`image_data`,
  `video_data`, `file_url`, or `mime_type`).
- **Check (no duplicates):** the conversation in Writ has each message
  once. The SQL in step 2 above, run without `LIMIT`, shows no repeated
  `external_id`.

### 8.2 A message arrives live

From the tester's Messenger, write to the Page.

- **Check:** within seconds the API's log shows `POST /v1/webhooks/meta`
  with status 200, and the message appears in Writ's Inbox. Its
  conversation moves to the top, open and unread.
- **Webhooks need a Live app.** An app in Development mode receives
  only the test notifications sent from Meta's dashboard (found on
  staging, 2026-12-19). Switch the app to **Live** for this check; see
  "Results so far" at the top.

### 8.3 A reply from Writ arrives in Messenger

In Writ, open the conversation and reply ("Thank you, we will call you
tomorrow.").

- **Check:** the reply shows *sending*, then *sent* (the worker sends it
  through `POST /{page-id}/messages`).
- **Check:** the tester sees it in Messenger, and the Page's inbox in
  **Meta Business Suite** (<https://business.facebook.com/latest/inbox>)
  shows it too.
- **Check:** the reply is in Writ **once**. Meta's `message_echoes`
  webhook for it is matched to the reply, not added again.

### 8.4 Comments arrive

From the tester, comment on the Page's post from step 2.

- **Check:** a comment thread appears in Writ's Inbox (**Comments**).
- Reply in public from Writ. **Check:** the reply shows under the comment
  on Facebook. Then hide the comment and show it again, and **check**
  Facebook does the same.
- This needs a Live app, as 8.2 does. **Unconfirmed:** whether `from`
  (the commenter) is present (decision 0035, "Not verified"). Write
  down what arrives.

### 8.5 A scheduled post publishes

In Writ, **Posts → New post** for the Page, with fictional text. Submit
it, approve it (as owner or admin), and schedule it a few minutes ahead.

- **Check:** at that time the worker publishes it, the post shows as
  published in Writ, and it appears on the Page.

### 8.6 Webhook deliveries and errors at Meta

- **Webhooks → Page → Test**, next to a field such as `messages`, sends a
  sample notification. **Check:** the API logs `POST /v1/webhooks/meta`
  with status 200. The sample's Page id is not one Writ has connected,
  so Writ drops it, which is correct.
- Meta reports failing webhook deliveries in the app dashboard's alerts
  and notifications, and may turn off a callback that keeps failing.
  **Check** where your dashboard shows this, and write it down for the
  staging runbook. Writ's own log is the most reliable record. It logs
  every webhook request without its content.

## Troubleshooting

| What you see | Likely cause | What to do |
|---|---|---|
| Meta: "The URL couldn't be validated" when saving the webhook | The tunnel is not running, the API is not running, or `META_VERIFY_TOKEN` differs from what you typed | `curl <tunnel>/healthz`; compare the token; restart the API after editing `.env` |
| API log: `POST /v1/webhooks/meta` 403 | The body's signature is not from your app's secret | `META_APP_SECRET` in `.env` is not this app's; fix it and restart the API |
| API log: 503 on the webhook | `META_APP_SECRET` or `META_VERIFY_TOKEN` is not set | Set both and restart |
| The API or worker will not start: "META_APP_ID and SOCIAL_DIR" or "…required with META_APP_ID" | Half a setup, or the stand-in still on | Set all four Meta values; unset `SOCIAL_DIR` |
| Facebook: "URL blocked" or "Can't load URL" in the login dialog | The redirect URI is not listed exactly (staging), or the app is Live and the redirect is `localhost` | Step 4; for a Live app, tunnel the web app and list its address |
| Meta's dashboard refuses a `localhost` redirect URI | Meta allows `localhost` by itself in Development mode | Leave it out (step 4) |
| Facebook's Instagram step: **Continue** greyed out | No Instagram account, and "only current" chosen | Choose "all current and future Instagram accounts" |
| Writ: "Meta did not accept the code: sign in with Meta again" (422) | The code expired or was used, the redirect URI differs, or a permission was refused (Graph error 100 or 200) | Connect again; check the redirect URIs and that `META_APP_ID` is the same in both `.env` files |
| Writ: connecting fails with 503 | Meta did not answer, or asked Writ to slow down | Try again in a minute |
| The account shows "Meta stopped accepting Writ's access" | Graph error 190 (token expired or revoked, subcodes 458–492). For example, you changed your Facebook password or removed the app from the Page | Connect the Page again |
| The history import shows "couldn't be brought in" | The worker's log says why, with Meta's code: 190 (token, see above), 200 or 10 (a permission missing, such as `pages_read_engagement`), or 80006 / 613 (rate limit, after 8 tries) | Fix the cause, then connect the Page again, which tries again |
| The history import shows "weren't brought in: connected to another workspace" | The Page was connected to another local workspace first | Expected (decision 0039). Test with a fresh local database if you need to |
| A reply fails: *window closed* | More than 24 hours since the person's last message (Meta error code 10, subcode 2018278) | Expected. Have the tester write again |
| A reply fails: *rejected* | Meta refused it for good (for example error 551, the person is unavailable, or a permission is missing) | Check the worker's log for the code |
| Nothing arrives from the tester | The app is in Development mode (it gets only dashboard tests), the tester has no role on the app (or has not accepted it), or the Page is not subscribed (`GET /{page-id}/subscribed_apps`) | Switch the app to Live; fix the role; connect again |
| No names on conversations | The Business Asset User Profile Access feature (before-launch) | Expected until Meta grants it |

Writ's logs never contain message text, names or tokens, only ids,
statuses and Meta's error codes and trace ids. Quote the code and trace
id, never a token, when asking Meta's support.

## Afterwards: remove the test data and disconnect

1. In Writ, **Inbox → Connected accounts → Disconnect** the Page. The
   worker then unsubscribes the Page from the app's webhook.
2. Delete the test conversations in Writ (owner or admin, each
   conversation's menu). Then remove them for good with the purge tool:

   ```sh
   cd api && DATABASE_URL=postgres://writ_owner:writ_owner_dev@localhost:54320/writ?sslmode=disable \
     ERASURE_KEY=<from .env> go run ./cmd/purge retention
   ```

   Or reset the local database completely: `make db-down`,
   `docker volume rm writ_postgres-data`, `make db-up && make migrate`.
3. At Meta: on the Page, **Settings → Business integrations** (or
   **Business Integrations** in your Facebook settings), remove the app.
   **Check:** `GET /{page-id}/subscribed_apps` no longer lists it.
4. Delete the test Page if you made one for this, and remove the tester
   from the app's roles. Delete the app (**App settings → Basic →
   Delete app**) unless you will use it again on staging.
5. Stop `cloudflared`. Remove `META_APP_SECRET`, `META_VERIFY_TOKEN`,
   `SOCIAL_TOKEN_KEY` and `META_APP_ID` from `.env` and
   `web/.env.local`, or comment them out.

## Sources

Read on 2026-12-09 at developers.facebook.com: Messenger Platform
Conversations API; Graph API reference for Page conversations,
Conversation and Message; Messenger Platform webhooks; Webhooks getting
started and Webhooks for Pages; Facebook Login security checklist;
Facebook Login for Business; Create an app.
