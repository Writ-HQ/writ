# Zitadel: sign-in for the web app

What to set up in Zitadel and on Vercel so the web app can sign people in
(decision 0011), and how to check it end to end. It follows
`zitadel-smoke-test.md`, which set up the project, the API's audience and
`devtoken`; do that first.

Items marked **confirm** are things the code deliberately does not
assume. Read the value from your own instance and write it down here once
known. Use a non-production instance and a test user with a second
factor. A token is a credential: do not paste one into a ticket, chat or
commit.

Which instance: staging's and production's own Zitadel (decision 0033,
`docs/runbooks/zitadel.md`), each with its own applications; locally,
the local Zitadel (`docs/runbooks/zitadel-local.md`), whose seed creates
the development application for you, with issuer `http://localhost:8180`
(plain `http` is allowed only for a loopback issuer). The Zitadel Cloud
development instance is used only until staging's instance runs, and
then deleted.

## 1. Two applications in the Writ project

Zitadel accepts patterns (`*`) in redirect URIs only in **Development
mode**, which also allows plain `http`. Development and previews need
both; production must have neither. So create two applications in the
same project as the API. Both get tokens with the project ID in `aud`, so
the API's `OIDC_AUDIENCE` stays the same.

| | Development application | Production application |
|---|---|---|
| Used by | `localhost` and Vercel previews | The production host only |
| Development mode | On | **Off** |

For each: **Project → New application → Web**, authentication method
**PKCE** (no client secret), then the URIs below, then create it.

Redirect URIs (where Zitadel sends the visitor back with a code):

| | Development application | Production application |
|---|---|---|
| Local | `http://localhost:3000/api/auth/callback` | none |
| Vercel previews | `https://<preview host pattern>/api/auth/callback` | none |
| Production | none | `https://<production host>/api/auth/callback` |

Post-logout redirect URIs (where Zitadel returns after sign-out; one per
language):

| | Development application | Production application |
|---|---|---|
| Local | `http://localhost:3000/en` and `http://localhost:3000/fr` | none |
| Vercel previews | `https://<preview host pattern>/en` and `https://<preview host pattern>/fr` | none |
| Production | none | `https://<production host>/en` and `https://<production host>/fr` |

- **Preview hosts.** On a preview without `APP_URL`, the web app uses
  the branch's stable URL, `VERCEL_BRANCH_URL`. It looks like
  `<project>-git-<branch>-<team>.vercel.app`. A pattern such as
  `<project>-git-*-<team>.vercel.app` would cover every branch.
  - [ ] **confirm** that Zitadel matches the pattern for both redirect
        URIs and post-logout URIs. If it does not for post-logout URIs,
        list the branches you use, or accept that sign-out from a preview
        stops at Zitadel.
  - Per-deployment URLs (those with a hash) cannot sign in unless they
    are registered.
  - Pattern written down: `__________`
- **Production host:** `__________` (once known).

Then, on each application's page:

- [ ] **Grant types:** Authorization Code and **Refresh Token**.
      **confirm** that the console offers Refresh Token for a PKCE web
      application. Without it, a session ends when its access token
      expires (an hour), and the user signs in again.
- [ ] **Token settings → Token type: JWT.** With the default opaque
      tokens the API answers 401 to everything (decision 0004). Leave
      "user info inside ID token" and "roles inside ID token" off: the
      API reads the profile from userinfo.
- [ ] **Client ID** of each, for `OIDC_CLIENT_ID`:
      development `__________`, production `__________`.

## 2. Instance (or organisation) settings

- [ ] **Login Behavior and Security → Register allowed: off** until
      sign-up opens. This is what decides whether anyone can create an
      account: the web app always shows its sign-up button. Zitadel applies it to
      its own pages, and Writ's API to Writ's (decision 0069, phase 4).
- [ ] **Force MFA** stays on (decision 0004, smoke test step 1).

### Opening sign-up (decision 0067)

Do these only when Writ opens self-service sign-up, in this order, and
on the development instance first. Until then Register allowed stays
off.

- [ ] **Identity providers: Google, Microsoft and Facebook.** Add each
      under Settings → Identity Providers with its own OAuth client (made
      in Google Cloud, Microsoft Entra and Meta for Developers, redirect
      URI as the console shows it), allowed for registration and linking,
      and turn on "External IDP allowed". Writ's own pages (decision
      0069, phase 5) offer whichever of these Zitadel has:
      - Google: Zitadel's Google template.
      - Microsoft: the Microsoft (Azure AD) template, tenant type common.
      - Facebook: the generic OAuth template, **named exactly
        `Facebook`**: authorization endpoint
        `https://www.facebook.com/dialog/oauth`, token endpoint
        `https://graph.facebook.com/oauth/access_token`, user endpoint
        `https://graph.facebook.com/me?fields=id,name,first_name,last_name,email`,
        scopes `email` and `public_profile`, ID attribute `id`.

      The button of each shows on the log-in page. Check that an
      account made through either still has to enrol a second factor
      (Force MFA), and that the email it brings is marked verified: the
      API keeps only verified addresses (decision 0004).
- [ ] **Passkeys.** Allow passwordless (passkey) sign-in (on by default
      in a new self-hosted instance; check it on Zitadel Cloud). On the
      local Zitadel, v4.21.0, a passkey alone satisfied Force MFA
      (decision 0004, 2026-12-11). **Check, with a
      real token and the smoke test, whether a passkey alone satisfies
      Force MFA** on this instance too, or whether Zitadel still asks for a second factor;
      write down what you saw: `__________`. Do not assume it from the
      documentation.
- [ ] **Sign-up limits.** Note what Zitadel offers against bulk
      registration on this version (lockout, captcha, rate limits) and
      what is turned on: `__________`. The firewall's `AuthRateLimit`
      rule stays the other limit; Writ itself only sees someone once
      they sign in.
- [ ] **Register allowed: on.**
- [ ] Then on the API `TENANT_SELF_SERVE=true` and `TENANT_TRIALS=true`,
      and on the web app `ABUSE_EMAIL` set, and redeploy.
- [ ] **Languages:** English and French allowed.
      **confirm** that the hosted login shows French when the web app
      sends `ui_locales=fr` (sign in from `/fr/app`).
- [ ] **OIDC token lifetimes and expiration:**
  - Access Token Lifetime: one hour or less (decision 0004).
  - Refresh Token Expiration and Refresh Token Idle Expiration: at least
    12 hours, the web session's own limit.
  - Values set: access `____`, refresh `____`, refresh idle `____`.

## 3. Vercel environment variables

Staging runs the web app on AWS instead (decision 0081): Terraform sets
these from `web_url` and `web_oidc_client_id`, and the session keys are
the secret `writ/<env>/web/session-secret` (runbooks/staging.md,
"Turning on the web app"). This section is for a deployment on Vercel.

Set these per environment in the Vercel project (Settings → Environment
Variables), then **redeploy**: Vercel applies a changed variable only to
new deployments. None of them is `NEXT_PUBLIC_`; the browser never sees
them.

| Variable | Development (local `.env.local`) | Preview | Production |
|---|---|---|---|
| `APP_URL` | `http://localhost:3000` | unset (uses `VERCEL_BRANCH_URL`) or the preview domain | `https://<production host>` |
| `OIDC_ISSUER` | the instance URL, no trailing slash | same | the production instance |
| `OIDC_CLIENT_ID` | development application | development application | production application |
| `SESSION_SECRET` | its own | its own | its own, marked Sensitive |
| `API_URL` | `http://localhost:8080` | the staging API | the production API |
| `SIGNIN_REQUIRE_MFA` | `false` with the local Zitadel (no Force MFA) | unset | unset |
| `SIGNIN_CLIENT_KEY` | the local API's (`make zitadel-seed`) | the staging API's, Sensitive | the production API's, Sensitive |
| `ERROR_REPORT_KEY` | optional; the local API's | the staging API's, Sensitive | the production API's, Sensitive |

Generate each `SESSION_SECRET` with `openssl rand -base64 32`, a
different one per environment. Changing it signs everyone out. To rotate
without that, set `SESSION_SECRET=<new>,<old>` for a day, then
`SESSION_SECRET=<new>`.

`SIGNIN_REQUIRE_MFA` unset means on: a sign-in whose ID token shows no
second factor is refused (decision 0069). `false` is accepted only with
a localhost `APP_URL`, so a deployed site cannot turn it off. Against
Zitadel Cloud with Force MFA on, check once that a sign-in with a
second factor still gets in.

### Writ's own sign-in pages (decision 0069)

With `SIGNIN_CLIENT_KEY` set (the same value as the API's, whose
`SIGNIN_*` secrets must be filled; runbooks/zitadel.md), the site can ask
for the email, password, passkey and code itself. Zitadel sends visitors
there only once a person switches it, in the console:

1. **Instance -> Features: turn "Login V2 required" off.** While it is
   on, Zitadel ignores every application's own login setting (checked on
   v4.21.0, `internal/query/oidc_client.go`).
2. **Writ web application -> Login: Login V2, base URI the site**
   (`https://<host>`, no path). Zitadel then sends sign-ins to
   `https://<host>/login?authRequest=...`.
3. **Every other application** (the Management Console, devtoken):
   Login V2 with Zitadel's own login (`https://auth.<host>/ui/v2/login`),
   or they fall back to the legacy login.
4. Sign in once with a password and a second step, and once with a
   passkey (only once `SIGNIN_PASSKEY_DOMAIN` is the chosen domain).
5. With a fictional account that has only a password, sign in and add an
   authenticator app: the app shows "Writ" beside the code (Zitadel's
   `ZITADEL_SYSTEMDEFAULTS_MULTIFACTORS_OTP_ISSUER`, set by Terraform).
6. With the same account, use "Forgot your password?": the email comes,
   its link sets a new password, and signing in still asks for the second
   step. Needs email set up (`MAIL_FROM`) on the API and the worker.

To switch back, turn "Login V2 required" on again: every application then
uses Zitadel's login, whatever it says. Locally,
`infra/zitadel/local/own-sign-in.py on|off` does all of this.

## 4. Check it end to end

Locally: run the API against the same instance (`make run`, with
`OIDC_AUDIENCE` set to the project ID), copy `web/.env.example` to
`web/.env.local` and fill it in, then `npm --prefix web run dev`.

- [ ] `http://localhost:3000/en/app` goes to Zitadel's sign-in, in
      English. `/fr/app` goes there in French.
- [ ] Sign in as the test user, with the second factor. You land back on
      `/en/app`. The sidebar shows the test user's name and email: they
      came from `GET /v1/me`, so the token reached the API.
- [ ] A deeper page comes back to itself: sign out, open
      `/en/app/contacts`, sign in, and you land on `/en/app/contacts`.
- [ ] In the browser's developer tools (Application → Cookies),
      `writ-session` is HttpOnly. `document.cookie` in the console does
      not show it.
- [ ] **Refresh.** Set the development instance's access token lifetime
      to 10 minutes for this check. Sign in, wait 6 minutes, move to
      another section: the page loads without a trip to Zitadel, and the
      `writ-session` cookie has a new value. Put the lifetime back.
- [ ] **Sign-out.** Account menu → Sign out. You pass through Zitadel
      and land on `/en`. **confirm** Zitadel returns without asking which
      session to end (the web app sends `client_id`, not an ID token).
      Then `/en/app` asks you to sign in again, with your password.
- [ ] **French sign-out:** the same from `/fr/app` lands on `/fr`.
- [ ] **Sign-up** (development instance only, with Register allowed on): `/en/signup` → Continue opens
      Zitadel's registration form, or, with Writ's own sign-in pages,
      asks for a name and an email, then the emailed code, a password
      and a second step. With Register allowed off it says Writ is not
      taking new accounts.
- [ ] **Disabled account:** set `disabled_at` for the test user (the SQL
      is in `api/db/migrations/00009_account_kill_switch.sql`). `/en/app`
      shows "Your account is disabled". Clear it again.
- [ ] **API down:** stop the API and reload `/en/app`. It shows "Writ
      can't be reached right now" after a second or so. Start the API;
      "Try again" works without signing in.
- [ ] **Refresh token rotation (optional).** **confirm** whether Zitadel
      refuses a refresh token that has already been used. The web app
      works either way (decision 0011). Knowing tells whether the
      follow-up about sharing refreshes across instances is needed.
      Result: `__________`

On a Vercel preview, repeat the first two checks and sign-out.

## 5. Record the outcome

- [ ] Fill in the blanks above, with the date and Zitadel version.
- [ ] Note the outcome in `docs/decisions/0011-web-sign-in.md` under
      "Not verified yet".
