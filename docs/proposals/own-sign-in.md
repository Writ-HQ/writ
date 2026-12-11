# Proposal: Writ's own sign-in pages, with Zitadel behind them

Date: 2026-12-11. Status: approved 2026-12-11, with the answers at the end. Part of #124.

## What changes

Today `/[locale]/login` and `/[locale]/signup` hold one button that sends
people to Zitadel's sign-in page (decision 0011). With this proposal,
people type their email, password, passkey and second-factor code into
Writ's own pages, in Writ's design, in English or French. Zitadel stays
the system of record for accounts, passwords and factors, and still
issues the tokens. It no longer shows any page to Writ's users.

This reverses one choice in decision 0011: "Writ never sees a password, a
second factor or a recovery code." With this proposal, they pass through
Writ's API on their way to Zitadel; they are never stored or logged.
A new decision note records that.

## The finding that shapes the design

**Zitadel does not enforce Force MFA when another login UI finishes a
sign-in.** Checked on the local Zitadel, v4.21.0 (2026-12-11): with Force
MFA on, a session that had checked only a user's password was accepted by
`CreateCallback`, which returned a code for the web app. Zitadel's docs say
the same in other words: "it's the responsibility of the client to check
whether that state is sufficient" (login-ui/session-validation).

So:

1. **Writ's code decides whether a sign-in is complete,** from Zitadel's
   login settings and the session's verified factors, before it asks
   Zitadel to finish. A test pins every combination.
2. **The token Zitadel issues must also say how the person signed in,**
   so the API can refuse a token without a second factor
   (`OIDC_REQUIRE_MFA`, built and off; before-launch.md's first item).
   That item moves from "before the penetration test" to "before this
   goes live": with Writ's own pages it is the second lock, not a nicety.
3. **The login client's token is as powerful as every user's password:**
   with it and a password, anyone can make a session and finish a sign-in.
   It lives only in the API (Secrets Manager), never in the web app.

## How it works

```
Browser            Web app (Next.js)         API (Go, module signin)        Zitadel
  | click Sign in      |                           |                            |
  |------------------->| /api/auth/login (PKCE, unchanged)                     |
  |<-------------------| redirect to /oauth/v2/authorize ------------------->  |
  |<------------------------------------------------------------- redirect to |
  |   /[locale]/login?authRequest=V2_...  (the app's login URI, set to Writ)   |
  | email, password,   |                           |                            |
  | passkey, code ---->| server action ----------->| POST /v1/sign-in/...       |
  |                    |                           |--- Session API ----------->|
  |                    |                           | checks the policy itself   |
  |                    |<-- next step, or done ----| CreateCallback ----------->|
  |<-- redirect to callbackUrl (/api/auth/callback?code=…, unchanged) ---------|
```

- **The OIDC flow is unchanged.** The web app still starts with
  authorization code and PKCE and ends at its own callback
  (`web/src/lib/auth/routes.ts`); the session cookie, refresh and sign-out
  stay as decision 0011 built them. Zitadel only redirects once, without
  showing a page.
- **Zitadel sends the web app's sign-in to Writ.** The "Writ web"
  application's login UI is set to Writ's web app (Zitadel's per-app login
  setting). Zitadel's own Login V2 stays running for the Zitadel console,
  which operators use.
- **All the logic is in Go** (CLAUDE.md: Next.js only renders and calls
  the API): a new module, `signin`, with public endpoints under
  `/v1/sign-in` (`security: []` in the spec, rate-limited). It talks to
  Zitadel's Session, User, Settings and OIDC services through its own
  interface (`signin.Zitadel`), with a fake for tests, as social and
  payments do.
- **The state between steps** (the auth request, Zitadel's session id and
  token, which steps are done, when it expires) is sealed by the API with
  a new key, `SIGNIN_STATE_KEY`. The web app keeps it in an httpOnly
  cookie for 10 minutes and sends it back with each step; it cannot read
  it. Nothing about an unfinished sign-in is stored in the database.
- **Passkeys use the site's own domain** as their relying-party id (for
  example `writ.ca`, which covers the app and `auth.` below it). The API
  passes it on every passkey and security-key challenge
  (`SIGNIN_PASSKEY_DOMAIN`); Zitadel's trusted domains list it.

### What counts as signed in

Decided in Go (`signin.Complete`), from Zitadel's login settings:

| Verified in the session | Force MFA on | Force MFA off |
| --- | --- | --- |
| Passkey, with user verification | Complete | Complete |
| Password + authenticator app code | Complete | Complete |
| Password + security key | Complete | Complete |
| Password + emailed code | Not complete: email codes are not a second factor in Writ | Complete |
| Password alone | Not complete: enrol or check a second factor | Complete |
| Google, Microsoft or Facebook | Not complete unless "Force MFA for local users only" is on | Complete |

Each factor must be verified within Zitadel's check lifetimes
(`passwordCheckLifetime`, `secondFactorCheckLifetime`,
`multiFactorCheckLifetime`), as Zitadel's own UI applies them. Force MFA
stays on in every deployed environment, so in practice only the first
three rows sign anyone in.

## The screens

All under `/[locale]`, in Writ's existing auth design (`AuthShell`), in
English and French:

1. **Email.** Unknown addresses go to the password step like known ones,
   so the page never says whether an account exists ("Ignore unknown
   usernames" on in Zitadel).
2. **Passkey or password.** If the person has a passkey, the browser asks
   for it at once; "Use my password instead" stays available.
3. **Second step** after a password: authenticator app code or security
   key, whichever they have.
4. **Set up a second step,** when they have none: a passkey (offered
   first), an authenticator app (QR code and secret), or a security key.
5. **Create an account:** name, email, password, the terms. Then a code
   emailed to them, then step 4. Only while sign-up is open (Zitadel's
   "Register allowed", checked by the API too).
6. **Forgot password:** email, then an emailed link back to Writ, then a
   new password. The page says the same thing whether or not the address
   has an account.
7. **Google, Microsoft and Facebook** buttons, through Zitadel's identity
   provider intents, for everyone, from the pilot on. They sign people in
   and, while sign-up is open, create accounts. Each account still sets up
   a second step (passkey first). Facebook has no ready-made template in
   Zitadel: it is a generic OAuth provider on Writ's Meta app, with
   Facebook Login's `email` permission (App Review, as for the inbox).

## Emails

Zitadel can send its own emails, but they would look and read unlike
Writ's. Instead the API asks Zitadel for the code (`returnCode`) and sends
it with Writ's mail (messaging, a River job, both languages), as it does
invitations. The code is in the job's arguments only as long as the job
lives, never in a log or a table, and expires as Zitadel says.

## Safeguards

- **Rate limits** on `/v1/sign-in`: per address and per email being tried
  (Redis, as today), stricter than the API's defaults. Zitadel adds its
  own delay after failed password and code checks ("tarpit", 1 second from
  the tenth failure, up to 10).
- **Lockout:** Zitadel's "maximum password attempts" is set (5 suggested)
  and checked against the Session API in the spike below. Unlocking stays
  an operator's task.
- **No enumeration:** the same answers and timing for unknown addresses,
  for sign-in, sign-up and forgotten passwords.
- **Nothing logged:** request bodies to `/v1/sign-in` are never logged;
  errors carry codes only. A test sends a password and checks it appears
  in no log line.
- **Security events:** failed sign-ins past the lockout, lockouts, and
  second factors added or removed are recorded in `security_events` once
  the person is known.
- **CSRF:** the steps are server actions (Next.js checks the origin) and
  the sealed state binds each step to the auth request.
- **The penetration test (week 15)** covers these pages and endpoints by
  name.

## Phases

Each is one pull request, with tests, the spec first and `make generate`.

0. **Spike and decision** (2–3 days). On the local Zitadel: confirm
   lockout counts Session API password checks; that a passkey registered
   with `writ.ca` signs in on the app; that "Ignore unknown usernames"
   hides unknown accounts from the Session API; the login client's
   permissions (`IAM_LOGIN_CLIENT`). Write the decision note (it reverses
   part of 0011). Add the authentication-method claim to the access token
   (a Zitadel action) and turn on `OIDC_REQUIRE_MFA` locally.
1. **Sign in** (1 week). `signin` module and endpoints, the policy table
   above, rate limits, the email, password, passkey and second-step
   screens. Docker-compose and Terraform: the login client token for the
   API, `SIGNIN_STATE_KEY`, `SIGNIN_PASSKEY_DOMAIN`, the app's login URI.
   An end-to-end test against the local Zitadel, like
   `infra/zitadel/local/passkey-check.py`, in CI.
2. **Second-step setup** (3–4 days). Passkey, authenticator app and
   security key enrolment, forced when missing; and in Settings, a
   person's own passkeys and second steps.
3. **Forgot password** (2–3 days), with Writ's emails.
4. **Create an account** (3–4 days), behind the existing sign-up flags
   (decision 0067), with the email code.
5. **Google, Microsoft and Facebook** (about 1 week), for every user,
   before the pilot.

About 4–5 weeks in all.

## What stays as it is

- The API's token check (decision 0004), the web session cookie and
  refresh (0011), Zitadel as the system of record, self-hosted in
  ca-central-1 (0033).
- `/[locale]/sign-in/[reason]` (session ended, can't be reached) and
  sign-out.
- Zitadel's Login V2, for the Zitadel console only.

## Answers (2026-12-11)

1. **Emails come from Writ,** through messaging, in both languages.
   Zitadel sends none to Writ's users.
2. **Emailed codes are not a second factor.**
3. **The production domain** will be given later. Until then the passkey
   domain is a setting (`SIGNIN_PASSKEY_DOMAIN`), and no passkey is made
   on a deployed environment before it is chosen.
4. **Google, Microsoft and Facebook** are offered to everyone, from the
   pilot on (phase 5).
