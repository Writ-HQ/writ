# 0069: Writ's own sign-in pages, and who enforces the second factor

Date: 2026-12-11

Issue #124. The plan is docs/proposals/own-sign-in.md, approved
2026-12-11. This note records phase 0: what Zitadel was seen to do, and
what Writ decides because of it.

## Decision

- **Writ shows its own sign-in pages** (email, password, passkey, second
  step, sign-up, forgotten password; Google, Microsoft and Facebook),
  and Zitadel works behind them through its Session API. This reverses
  one choice in decision 0011: passwords and second-factor codes now pass
  through Writ's API on their way to Zitadel. They are never stored or
  logged. Everything else in 0011 stands: the OIDC flow with PKCE, the
  sealed session cookie, refresh and sign-out.
- **Writ's API decides when a sign-in is complete** (module `signin`,
  phase 1), from Zitadel's login settings and the session's verified
  factors, before it asks Zitadel to finish. The table is in the
  proposal. Emailed codes never count as a second factor.
- **The web app refuses a sign-in whose ID token shows no second
  factor** (`amr` without `mfa`), and revokes its refresh token
  (`web/src/lib/auth/routes.ts`; problem page `rejected`). This is the
  second lock: Zitadel computes `amr` from its own session, so a mistake
  in Writ's API cannot get past it. It is on unless `SIGNIN_REQUIRE_MFA`
  is `false`, and `false` is refused unless `APP_URL` is localhost
  (the local Zitadel does not force a second factor; its seed prints the
  line).
- **Zitadel locks an account after five wrong passwords or five wrong
  codes** (Terraform, instance defaults; Zitadel's default never locks).
  Unlocking stays an operator's task in the console.
- **Writ's API answers an unknown email exactly as a wrong password,**
  in content and in timing, because Zitadel does not (below).

## What Zitadel does (local Zitadel v4.21.0, 2026-12-11)

Checked by `infra/zitadel/local/session-check.py`, which signs in as the
API will: as the login client (`IAM_LOGIN_CLIENT`), through the Session
API, finishing the web app's auth request with `CreateCallback`. Run it
again after every Zitadel upgrade.

| Check | Seen |
| --- | --- |
| Force MFA on, session with only a password | `CreateCallback` accepted it and returned a code. ID token `amr`: `["pwd"]` |
| Password and authenticator app code | Accepted. `amr`: `["pwd","otp","mfa"]` |
| Passkey, challenged from the web app's origin (`http://localhost:3000`, domain `localhost`) | Accepted. `amr`: `["user","mfa"]` |
| Three wrong passwords, lockout maximum 3 | Each "Password is invalid"; then the right password refused ("NotActive") and the user `USER_STATE_LOCKED` |
| Unknown login name, "Ignore unknown usernames" on | 404 "User could not be found", against 400 "Password is invalid" for a known one |

Also from Zitadel's documentation (login-ui/session-validation, the OIDC
claims table, Actions v2), read the same day:

- "It's the responsibility of the client to check whether that state is
  sufficient": a login UI that finishes sign-ins must enforce the policy
  itself. The first row shows it.
- **Access tokens never carry `amr`** (claims table: ID token yes, access
  token no), and the `preaccesstoken` action is not given the session or
  its factors. So the API's own MFA check (`OIDC_REQUIRE_MFA`, decision
  0004) still cannot be turned on, and the second lock is in the web
  app's callback instead, where the ID token is.

## What follows

- **The login client's token can finish anyone's sign-in with only their
  password.** The API holds its own (phase 1), from Secrets Manager; the
  web app never does.
- **Tokens that do not come through the web app** (`cmd/devtoken`, the
  device flow) still pass through Zitadel's own Login V2, which enforces
  Force MFA itself.
- **Passkeys are made on the production domain,** which is not chosen
  yet; `SIGNIN_PASSKEY_DOMAIN` is a setting, and no passkey is made on a
  deployed environment before it is chosen.
- Before-launch.md's first item now says why the access-token check stays
  off and what replaced it.

## Phase 1a: the API (2026-12-11)

Package `signin` serves `POST /v1/sign-in/start`, `/password`,
`/passkey` and `/code` (public in the spec, `security: []`).

- **Only the web app's server calls them.** It sends `Writ-Sign-In-Key`
  (`SIGNIN_CLIENT_KEY`, compared in constant time); without the right
  one the answer is 404, as for an unknown path. A server without
  `SIGNIN_ZITADEL_TOKEN` answers 503 `provider_not_configured`.
- **Limits.** The address limiter skips these paths (the web app calls
  for everyone); the handler counts the visitor's address the web app
  forwards (`Writ-Client-Address`, 30 a minute) and each login name (20
  in 15 minutes), on top of Zitadel's lockout.
- **State.** Each step answers a state sealed with AES-GCM under
  `SIGNIN_STATE_KEY`: the auth request, Zitadel's session id and token,
  the user id, a hash of the login name and the step, for 10 minutes
  from the first step. It holds no email address. A step out of order
  is 422.
- **Unknown addresses** get the answer a password-only account gets
  (`password`, after a delay like the further calls an account needs),
  then `sign_in_failed`, as a wrong password does. A locked account is
  told so (`sign_in_locked`) only at the password, as Zitadel's own pages
  do. Every address is offered a passkey at the first step (see "The
  same first step for every address", 2026-12-16). Known gap: only a
  real account can be locked, so the difference can be learned by
  trying; the per-login limit slows that.
- **When a session finishes** is decided in `complete` (policy.go):
  a passkey that verified the user within the multi-factor lifetime; a
  password with an authenticator app or a security key within their
  lifetimes; or a password alone only when neither Force MFA setting is
  on. Emailed and text-message codes never count. After a password, an
  authenticator app is asked for first, then a security key, then a
  passkey; with none, `setup_required` (setting one up is phase 2).
- **The callback** Zitadel returns must start with the web app's
  `WEB_URL/api/auth/callback?`, or the step fails as a misconfiguration
  (the URL holds a code, so it is not logged).
- Checked end to end against the local Zitadel by
  `infra/zitadel/local/signin-api-check.py` (password alone, password and
  authenticator app with a wrong code first, passkey, unknown address,
  wrong key). Terraform: `own_sign_in_enabled` makes the three secrets
  empty, for a person to fill, and `signin_passkey_domain` sets the
  domain once it is chosen.

## Phase 1b: the pages (2026-12-11)

- **Where.** Zitadel sends a sign-in to the web application's login UI as
  `/login?authRequest=...`; the locale prefix is added as for any page.
  `/[locale]/login` with an `authRequest` shows Writ's steps (email, then
  passkey or password, then code or security key); without one it is the
  page it was. Without `SIGNIN_CLIENT_KEY` it says sign-in is not set up.
- **Server action, no logic.** Each step is a server action that passes
  the form to the API with the key and the visitor's address (the last
  `X-Forwarded-For` entry, which the nearest proxy wrote), keeps the
  API's sealed state in an httpOnly cookie (`writ-sign-in-step`, ten
  minutes, `__Host-` over https) and words the answer. The email stays in
  the browser's page state only.
- **The browser goes to the callback itself.** A `redirect()` from a
  server action is followed on the server, with the action's cookies,
  and the PKCE attempt cookie is only sent to `/api/auth`: the callback
  then found no attempt. The action returns the callback URL instead,
  checked to be this site's.
- **Switching Zitadel to the pages** needs the instance's "Login V2
  required" off: while it is on, Zitadel ignores each application's login
  setting (v4.21.0, `internal/query/oidc_client.go`). The web application
  then points at the site, and every other application (the console,
  devtoken) at Zitadel's Login V2, or they fall back to the legacy login.
  A person does this per environment (runbooks/zitadel-web-app.md);
  locally `own-sign-in.py on|off`.
- Checked in a browser against the local Zitadel by
  `infra/zitadel/local/sign-in-pages-check.py`: a password (Force MFA
  off), an unknown address answered as a wrong password, a password and
  an authenticator app with a wrong code first, a passkey asked for at
  once, and the French pages. Neither log held an email address or a
  password.

## Phase 2a: adding a second step while signing in (2026-12-11)

- **When.** Under Force MFA, a password-only account used to get
  `setup_required` and a page that said to contact Writ. Now
  `setup_required` carries a state and the second steps the instance
  allows (`setup_methods`, from Zitadel's login settings: passkey, then
  authenticator app, then security key). With none allowed it still says
  to contact Writ.
- **The API.** `POST /v1/sign-in/setup` starts one (an app's `otpauth`
  link and key, or the options for `navigator.credentials.create`);
  `POST /v1/sign-in/setup/finish` takes the app's first code or the new
  credential. Only from the set-up step, only while the password check
  is within its lifetime, only for a method on offer, and only for an
  account that has no second step, checked again each time. Zitadel's
  user service does the work with the same login-client token, with no
  registration code. Another method may be chosen until one is finished:
  an app added again replaces one never verified.
- **A password alone adds the first second step,** as Zitadel's own
  Login V2 allows under Force MFA. Someone who has the password of an
  account with no second step could add their own. Lockout after five
  wrong passwords and the per-address and per-login limits still apply.
  Telling the person by email is deferred (before-launch.md).
- **An app finishes the sign-in with its first code:** the code verifies
  the app and checks the session. A passkey or security key, once
  registered (named "Passkey, YYYY-MM-DD" or "Security key, YYYY-MM-DD"),
  is then used once, since only a WebAuthn check with a challenge counts
  for the session.
- **The QR code is drawn by the web server** (npm `qrcode`, MIT) as an
  SVG data URL, so the app's secret goes to no other service; the key is
  shown under it for typing in. Apps show "Writ" beside the codes
  (`ZITADEL_SYSTEMDEFAULTS_MULTIFACTORS_OTP_ISSUER`, in Terraform and
  docker-compose; Zitadel's default is ZITADEL).
- **Passkeys and security keys are created only on a click:** some
  browsers allow `navigator.credentials.create` only right after the
  person acts.
- Checked in a browser against the local Zitadel
  (`sign-in-pages-check.py` 6 to 8): a password-only account under Force
  MFA was offered all three, and adding each reached the app. The API's
  log held no email address, secret or code. The web app's development
  log did hold the app's key, as `next dev` prints what server actions
  are given (a production server does not); phase 2b turned that off.

## Phase 2b: one's own sign-in methods, in Settings (2026-12-11)

- **What.** Settings -> Your sign-in (`/app/settings/sign-in`) lists a
  person's passkeys, authenticator app and security keys, and adds or
  removes them. It is the person's own, not a workspace's: every role
  has it, and it works in a read-only workspace. Shown only where Writ
  runs its own sign-in. The API is `/v1/me/sign-in-methods` with
  `/confirm`, `/add`, `/add/finish` and `/remove`, for the caller's own
  account only; API keys may not call it.
- **Who they are is asked first.** An unattended browser or a stolen
  access token must not be enough to add a passkey and keep the account.
  Zitadel's access tokens carry no `auth_time` (checked on v4.21.0), so
  the API cannot tell a recent sign-in. It asks instead, in a new Zitadel
  session linked to no auth request, which signs nobody in: a passkey,
  or the password and, when the account has one, its second step, whether
  or not MFA is forced. An account with only a password confirms with
  that alone, as it adds its first second step with that alone (2a).
- **The confirmation lasts ten minutes.** It is a sealed state naming the
  person, kept in an httpOnly cookie; adding does not extend it. Sign-in
  states and these do not work in each other's place, nor one person's
  for another. Tries are limited per account, as a sign-in's are per
  login name.
- **The last way in stays** (409 `last_sign_in_method`): after a removal
  the person must still have a passkey, or a password with an app or a
  security key, even where MFA is not forced.
- **Recorded.** `sign_in_method.added` and `.removed` in security_events,
  with the kind. The event is written, then Zitadel changed, then the
  transaction committed, holding the person's row: no change without its
  event (unless the commit itself fails), and one person's changes run
  in turn. A database connection is held for the length of Zitadel's
  answer (at most its ten-second timeouts), which the limit keeps rare.
- **Names.** Zitadel keeps "Passkey, 2026-12-11"; the page shows the day
  in the person's language. Two added on one day look the same; naming
  them can come later.
- **Not yet:** an email when a method changes (before-launch.md), and
  security events for lockouts and for steps added while signing in.
  Removing a method does not end other sessions.
- Checked in a browser against the local Zitadel
  (`sign-in-pages-check.py` 9).

## Phase 3: a forgotten password (2026-12-11)

- **What.** "Forgot your password?" at the password step leads to
  `/[locale]/forgot-password`, which asks for an address. Writ emails a
  link, in both languages; `/[locale]/reset-password#<token>` takes the
  new password. The API: `POST /v1/sign-in/forgot-password`,
  `/reset-password/check` (what the password must have) and
  `/reset-password`, for the web app's server only, as every sign-in step.
- **A reset signs nobody in.** The person then signs in with the new
  password and their second step. It does not unlock a locked account
  (Zitadel keeps it locked), and its emailed code is never a second
  factor.
- **The answer is the same for every address,** and takes at least 0.8 to
  1 second, longer than the work it covers. A link goes only to an
  active account with a password, at its verified address. Five links an
  hour per login name, on top of the sign-in limits. An outage partway
  through would still tell the two apart; that is accepted.
- **The link** holds Zitadel's code (an hour, once, replaced by a newer
  one) sealed under `SIGNIN_STATE_KEY`. Zitadel's code is six characters
  and wrong tries do not lock it; sealed, none can be tried through Writ.
  The token stays in the fragment, so no server logs it, and Writ's own
  emails now mark their links ses:no-track, so that SES's click links
  never carry it.
- **The API gets the code; the worker only sends the email.** The plan put
  the code in the job's arguments. They hold it sealed a second time, with
  the Writ user's id and no address, so the database never holds a working
  link. The worker gets `SIGNIN_STATE_KEY` to open it, and not the Zitadel
  token, which can finish anyone's sign-in.
- **After it,** a second email says the password changed, and
  `password.reset` is in security_events, written as 2b's events are.
- **Someone who never signed in** gets their Writ user when they ask for a
  link, as at a first sign-in, so the email has an address to go to. An
  account disabled in Writ gets no link.
- **Not yet:** a reset does not end sessions already open. On v4.21.0 a
  refresh token still worked after the reset, and after its Zitadel
  session was deleted (before-launch.md). Switching language on the
  reset page loses the link's token; the email has a link for each.
- Checked in a browser against the local Zitadel
  (`sign-in-pages-check.py` 10). No address, password or token was in any
  of the three logs, nor an address in the job's arguments.

## Phase 4: creating an account (2026-12-11)

- **What.** The sign-up page's button, and an invitation's, start a
  sign-in with `prompt=create`. Zitadel sends it to the same
  `/login?authRequest=...` as any other; the page asks the API which it is
  (`POST /v1/sign-in/request`) and sends a newcomer on to
  `/signup?authRequest=...`, a page of its own so that nothing can swap
  the form for another halfway. It asks for a name and email, an
  emailed code, a password, then phase 2a's second step, and into Writ.
  The API: `POST /v1/sign-in/sign-up`, `/sign-up/code` and
  `/sign-up/password`.
- **The password comes after the code,** not before as the plan had it.
  Writ would otherwise have to keep it between the two. Zitadel hears of
  the account only at the end, with its address already verified, so an
  address nobody proved never holds an account.
- **"Register allowed" is applied by Writ's API.** Zitadel creates
  accounts for the login client whatever it says (checked on v4.21.0). The
  API reads it when the code is asked for and again before the account is
  made: `403 sign_up_closed`. It stopped invited people too; it no longer
  does (below).
- **The answer is the same for every address,** and takes as long as a
  forgotten password's. One with an account is emailed that it has one,
  and no code; its code step answers like any wrong code.
- **Five tries at a code, for 30 minutes,** counted in the database: the
  rate limiter lets requests through when Redis is down, and six digits
  can be guessed. Table `sign_ups` holds the address, the name and the
  code sealed under `SIGNIN_STATE_KEY`; row-level security shows a row
  only to a transaction that names its id. The job that emails the code
  holds the id alone. Once the account exists the row is emptied, and
  `purge retention` removes it once it runs out.
- **Limits:** five codes an hour per address and 20 an hour per visitor,
  on top of the sign-in limits. This is the limit on registering that
  decision 0067 left out. They need Redis.
- **Time.** The web app's sign-in attempt lasts an hour when it is to
  create an account (ten minutes otherwise), as the email may be slow.
- **Not done:** which version of the terms someone accepted is not
  recorded, as before.
- Checked in a browser against the local Zitadel
  (`sign-in-pages-check.py` 11). Neither server log held an address, name,
  password or code, and the web log no address; an address with an account
  and one without took 0.82 to 1.01 seconds alike.

## Phase 5: Google, Microsoft and Facebook (2026-12-11)

- **What.** The log-in page offers each provider that Zitadel has, above
  the email field. `POST /v1/sign-in/provider` starts a Zitadel identity
  provider intent, the browser goes to the provider and comes back,
  through Zitadel, to `/login/provider`, and `/provider/finish` goes on.
  The sign-up page has the same buttons.
- **A provider is a first step, as a password is.** The second step is
  still asked for, or added. It alone completes a sign-in only when
  neither Force MFA setting is on. The plan let "local users only" mean
  that too, but the web app refuses an ID token without `mfa`.
- **Never matched by address.** A provider's account connected to no Writ
  account is asked what it is, in the same words whether or not its
  address has one: some Microsoft and Facebook addresses were never proved.
  Its owner logs in to Writ the usual way to connect it, and it is
  connected only once that sign-in is complete, second step included; or
  they create an account.
- **Creating an account** asks for no password. Google's word for an
  address it verified is taken, if that is the address given (`409
  account_exists` when it has an account: Google proved it is theirs).
  Any other gets phase 4's emailed code. "Register allowed" still applies.
- **"External IDP allowed" is applied by Writ's API,** like "Register
  allowed": Zitadel starts an intent whatever it says (v4.21.0).
- **The link back works in one browser.** It carries a random value that
  must match the sealed state in the cookie, so a link with someone
  else's intent signs nobody in. An intent signs in once.
  Zitadel puts its token in that link's query, so the load balancer's
  access log holds it, as it does an OAuth code; it is no use without the
  cookie and the API's Zitadel token.
- **Settings** lists connected accounts and disconnects them, as security
  events. A person with no password confirms with their second step, and
  cannot remove the last way in. Connecting is done from the log-in page.
- **Zitadel has no Facebook:** it is a generic OAuth provider, which must
  be named exactly `Facebook`.
- **Found on the way:** for a moment after it creates a user, Zitadel
  answers that there is no such user, so that a right code was sometimes
  refused as too old although the account was made. Phase 4 had this too.
  The API now waits until Zitadel finds the user.
- **Not done:** no real Google, Microsoft or Facebook has been tried
  (before-launch.md). Someone who starts at the log-in page and creates
  an account has ten minutes to enter the emailed code, the life of the
  web app's sign-in attempt, not the hour they get from the sign-up page.
- Checked in a browser against the local Zitadel and a stand-in Facebook
  (`infra/zitadel/local/providers-check.py`). The API's and the worker's
  logs held no address, name or token.

## Invited people, while sign-up is closed (2026-12-11)

- **Someone with a pending invitation may create an account** while
  "Register allowed" is off, with a password or a provider: whoever runs
  a team decides who joins it, and an operator no longer makes their
  account in Zitadel.
- **It takes the invitation's token and the address it was sent to,**
  checked when the code is asked for and again before the account is made
  (revoked meanwhile: refused). The address alone is not enough, as the
  page would then tell anyone which addresses were invited. The emailed
  code is still asked for, or Google's word for that same address.
- **The token** waits in the tab's storage, as it did while signing in,
  goes to the API in a request body, and between steps is in the sealed
  state. Opening the link in one tab and signing up in another shows the
  closed page.
- **`find_invitation`** finds a token's pending invitation across tenants,
  as `find_petition` does, since a newcomer has no user for row-level
  security to go by. A read-only or deleted workspace's does not count.
- Such a person is a user like any other: with `TENANT_SELF_SERVE` on,
  they may also create a workspace.
- Checked in a browser against the local Zitadel: no invitation, a wrong
  token, another address, a used invitation in French, and one from the
  link to the workspace.

## Telling people their sign-in changed (2026-12-16)

A password alone can add the first second step to an account that has
none (phase 2a), so whoever knows the password could add their own.
Every added or removed way to sign in is now emailed to its person, in
their language, so they notice one they did not make:

- **Where:** in Settings (phase 2b), adding a second step while signing
  in (phase 2a), and connecting a Google, Microsoft or Facebook account
  (phase 5). Changes while signing in are now recorded as
  `sign_in_method.added` security events too (`method` is `google`,
  `microsoft` or `facebook` for a connection), through
  `auth.SignInMethods.ChangeAs`, which finds or makes the user as a
  reset does. A disabled account changes nothing.
- **Not told:** an account being created, of its own first second step.
- **How:** the job `signin.method_changed` (user id, added, method; no
  address) is queued in the event's transaction, only with `MAIL_FROM`,
  and the worker sends it to the verified address with a link to
  Settings, Your sign-in. The French sentences name a *façon*, so they
  agree whatever the method.

## The same first step for every address (2026-12-16)

Until now an account with a passkey was asked for it at once, so the
first step told anyone which addresses had a passkey. Now every address
gets the same answer: `password`, with `webauthn_options` to use a
passkey instead on a click ("Use a passkey instead").

- An account with a passkey gets Zitadel's real challenge; it no longer
  says whether a password is also allowed (`password_allowed` is left
  for the passkey step in Settings).
- Any other address (no account, no passkey, locked) gets a decoy of the
  same shape: a fresh random challenge, the passkey domain, five minutes,
  user verification required, and one credential id that is an HMAC of
  the login name under a key derived from `SIGNIN_STATE_KEY`, so it is
  the same each time for an address, as a real one is. Its passkey is
  refused as a wrong one would be (`sign_in_failed`, after a delay); a
  locked account's as `sign_in_locked`.
- The shape was read from the local Zitadel (v4.21.0): `challenge`,
  `rpId`, `timeout` 300000, `userVerification` "required" and
  `allowCredentials` with one 32-byte id per passkey. The browser no
  longer opens the passkey prompt by itself.
- Known gap: an account with two passkeys has two credential ids, a
  decoy one. Most accounts have one.
- Checked against the local Zitadel with `signin-api-check.py`; the
  first step of an unknown address and of a password account now have
  the same fields.

## Signing out everywhere, and the API's own MFA check (2026-12-16)

Checked on the local Zitadel (v4.21.0): a password reset makes the
current access token inactive, but the refresh token keeps working and
its new tokens are valid. Deleting the Zitadel session does not stop it
either, and no Zitadel API revokes another user's refresh tokens. Access
tokens carry neither `auth_time` nor `amr`, and the `preaccesstoken`
action is not given the session. Token introspection (RFC 7662) does
give both, for refreshed tokens the first sign-in's.

- **Introspection.** With `OIDC_INTROSPECTION_CLIENT_ID` and
  `OIDC_INTROSPECTION_CLIENT_SECRET` (an API application in the Writ
  project, Basic authentication), `auth.Introspector` asks Zitadel about
  each token the JWT check accepts. An answer is kept for five minutes at
  most (never past the token's expiry), so a busy user costs one call per
  API task every five minutes, and a token Zitadel stops holding valid is
  refused within that. Not active, another subject, or no `auth_time` is
  `unauthenticated`; Zitadel unreachable is 503, never a pass.
- **Signing out everywhere.** A password reset sets
  `users.sessions_ended_at` in the reset's transaction (only if Zitadel
  accepted the new password). The API refuses a token whose sign-in
  started before it: `401 session_ended`. The web app sends the person to
  log in again (`prompt=login`). Without introspection nothing is
  refused, and the API logs a warning at start.
- **MFA.** `amr` now comes from introspection, so `OIDC_REQUIRE_MFA` with
  `OIDC_MFA_METHODS=mfa` works: every sign-in with a second step
  (password and code, passkey, provider and second step) carries "mfa".
  Terraform sets both with `own_sign_in_enabled`, beside the web app's
  `SIGNIN_REQUIRE_MFA`, and makes the two introspection secrets.
- Locally, `make zitadel-seed` makes the application `Writ API (local)`
  and prints its settings (a new secret on each run). The local Zitadel
  does not force a second step, so `OIDC_REQUIRE_MFA` stays off there.
- Signing out everywhere (2026-12-16): Settings -> Your sign-in has a
  button, after a confirmation, that sets the same column through POST
  /v1/me/sign-out-everywhere, for a lost phone or a shared computer. It
  ends this login too, records `sessions.ended` as a security event, and
  the browser then signs out at Zitadel as the log-out button does. It
  asks nothing more of the person: ending logins harms no one, and a
  thief holding the session would end their own. On a server without
  introspection it is 503 provider_not_configured, since it would end
  nothing there.
- On staging since 2026-12-16: the application `Writ API` (Basic) in the
  Writ project, its two secrets filled through a script that checked them
  with Zitadel first, and the API started with `token_introspection` and
  `mfa_required` true. A real sign-in with a passkey reached the app and
  no token was refused. Everyone signed in before had to sign in again
  once: tokens made before the application existed do not name it, so
  Zitadel does not answer for them. The reset itself was not tried on
  staging (the test account has no inbox); CI's sessions-check covers it.

## Checked in CI (2026-12-16)

The workflow "Sign-in checks" (`.github/workflows/signin-checks.yml`)
starts the compose Zitadel (the image `release.json` pins), the database
and the API built from the commit, seeds Zitadel, and runs
`session-check.py`, `passkey-check.py`, `signin-api-check.py` and
`sessions-check.py`, with Playwright's Chromium for the passkeys. The API
runs as a deployment with own sign-in would: introspection on and
`OIDC_REQUIRE_MFA` with `mfa`. It runs on pull requests that touch the
sign-in and auth packages, migrations, the local Zitadel or its image,
every night (what is checked is Zitadel's behaviour, which a new image
can change), and by hand. About eight minutes a run with the browser
checks below. The seed's tokens and
keys are of a throwaway instance and masked in the log anyway.

Since the same day it also runs the browser checks. It builds the worker
and the web app, starts the API again as a developer's computer has it
(no MFA check of its own, so that a password alone may reach the app
while Force MFA is off; `MAIL_FROM`, with the worker writing reset links
and sign-up codes to `MAIL_DIR`), switches the web application to Writ's
pages with `own-sign-in.py on`, and runs `sign-in-pages-check.py` and
`providers-check.py`. Zitadel starts with `providers.compose.yml` from
the beginning, so that it may call the stand-in Facebook on the runner.

Its first runs found three things the checks had missed by hand:

- Both checks predated the terms window before an account's first code
  (decision 0074); they now agree to the terms.
- A real fault: the home page frames the preview, whose links into the
  app Next.js prefetches. Signed out, each prefetch reached
  `/api/auth/login`, asked Zitadel for a sign-in and replaced the
  attempt cookie, so a sign-in in another tab of the same browser failed
  its state check ("sign-in failed"). `/api/auth/login` now answers a
  prefetch, a router fetch or a frame with 204 and no cookie; when a
  person really goes there, Next.js loads it as a page, which starts the
  sign-in. A failed code exchange now logs which check it did not pass
  (oauth4webapi's fixed message, never the token's claims).
- Once, Zitadel did not yet know a user it had just created when the
  session check asked for a session; that check now reports such a
  refusal instead of crashing, and passed on the next run.

