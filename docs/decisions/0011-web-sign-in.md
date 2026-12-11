# 0011 — Sign-in for the web app

Date: 2026-11-30

The web app signs people in through Zitadel and calls the API as them.
The API side is unchanged: it verifies the access token on every request
(0004). This note is about the browser and the Next.js server.

## Decisions

- **Authorization code with PKCE against Zitadel's hosted login.** Writ
  never sees a password, a second factor or a recovery code. The web app
  is a public client (no secret): PKCE (S256), a random `state` and a
  `nonce` protect the exchange. Sign-up is the same flow with
  `prompt=create`, which opens Zitadel's registration form. The
  visitor's language is passed as `ui_locales`.
- **Library: `openid-client` v6, with `jose` v6 for the cookies.**
  - Not Auth.js: v5 is still a beta (`5.0.0-beta.32`). Since September
    2025 it has been maintained by the Better Auth team for security and
    urgent fixes only, and its README tells new projects to start with
    Better Auth.
  - Not Better Auth: it brings its own user and session model, usually
    with a database. Account logic would then live in Next.js, against
    "all business logic in Go". The web app needs an OIDC client and a
    sealed cookie, nothing more.
  - `openid-client` is OpenID-certified; `jose` already comes with it.
    As with `go-jose` in 0004, the refresh rules and the handling of
    "refused" against "cannot tell" are our own code, with tests.
  - Both run on the Node.js runtime, which is what Next.js 16 runs
    `proxy.ts` on.
- **Three routes, outside the locale tree:** `GET /api/auth/login`,
  `GET /api/auth/callback`, `POST /api/auth/logout`
  (`web/src/lib/auth/routes.ts`). Every redirect URI is built from
  `APP_URL`, never from the request's `Host` header.
- **Tokens stay on the server.** The access and refresh tokens are kept
  in one cookie, `__Host-writ-session`:
  - encrypted and authenticated (JWE, `dir` + `A256GCM`) with
    `SESSION_SECRET`;
  - httpOnly, Secure, SameSite=Lax, host-only, path `/`.
  - On `http://localhost` it is `writ-session` without Secure, because
    browsers differ on Secure cookies there.
  - Nothing is in `localStorage`, and client JavaScript cannot read it.
  - It holds the subject, the access token and its expiry, the refresh
    token and the sign-in time.
  - `SESSION_SECRET` may list several keys, so they can be rotated: the
    first encrypts, all of them decrypt.
- **No ID token is kept.** Zitadel's end-session endpoint accepts
  `client_id` instead of `id_token_hint`. Keeping it out also keeps the
  cookie small: one that would pass 3800 bytes is refused, because
  browsers silently drop cookies over about 4 KB, and the visitor would
  then loop back to sign-in.
- **A session ends 12 hours after sign-in,** however often it is
  refreshed; then the user signs in again. Zitadel's own session may make
  that a single click.
- **The sign-in attempt** (verifier, state, nonce, where to return, and
  the language) is kept in a second sealed cookie, sent only to
  `/api/auth` and valid for 10 minutes.
- **Where to return after sign-in** comes from a query string, so only a
  path under `/en` or `/fr` is accepted; anything else goes to
  `/[locale]/app`.
- **The token is refreshed in `proxy.ts`, 5 minutes before it expires.**
  `proxy.ts` is the one place that can give the new token to the page
  being rendered (on the forwarded request's cookies) and also store it
  in the browser (on the response). Server components only read the
  session.
- **A refresh never signs out a user whose token still works.**
  - Zitadel returns a new refresh token on each refresh, and its docs do
    not say whether the old one stops working. So two requests refreshing
    at once could race.
  - Refreshes of the same token are shared within a server instance, and
    the result is reused for 60 seconds.
  - A failed refresh keeps a usable token: the winning request's cookie
    replaces it on the next request.
  - The session ends only when the token has expired and Zitadel refuses
    the refresh (`invalid_grant`).
  - If Zitadel cannot be reached, the user sees a "can't be reached"
    page and stays signed in.
- **`/[locale]/app` needs sign-in, checked twice.** `proxy.ts` sends a
  signed-out visitor to sign in and back to the same page. The `/app`
  layout checks the session again, because Next.js advises against
  relying on proxy alone. Layouts do not render again when moving between
  sections, so each page or server action that reads data calls
  `requireSession` itself.
- **The API is called from server code only,** through the generated
  client (`web/src/lib/api/server.ts`), with `Authorization: Bearer`.
  `API_URL` is a server-only setting. Each request times out after 10
  seconds. One function (`web/src/lib/api/call.ts`) decides what each
  answer means:

  | API answer | Web app |
  |---|---|
  | 401 `unauthenticated` | Sign in again |
  | 401 `mfa_required` | Sign in again with `prompt=login` |
  | 401 `account_disabled` | A page saying the account is disabled |
  | 503, or connection refused | Retry twice (250 ms, then 1 s), then a "can't be reached" page; still signed in |
  | 502, 504, timeout, other errors | The "can't be reached" page, without retrying |

  A 401 within two minutes of signing in shows a page instead of signing
  in again, so that a misconfigured audience cannot loop.
- **Sign-out:**
  - POST only, and only from this site (checked on the `Origin` header,
    or `Sec-Fetch-Site`).
  - It clears the session.
  - It revokes the refresh token (best effort, 3 seconds).
  - It then goes to Zitadel's end-session endpoint with `client_id`,
    `post_logout_redirect_uri` (`APP_URL/<locale>`) and `ui_locales`.
  - If Zitadel cannot be reached, the user is still signed out of Writ.
- **Each problem has a page:** `/[locale]/sign-in/[reason]`, in both
  languages, for cancelled, failed, not set up, unavailable, disabled and
  rejected. A missing setting fails closed: nobody gets into `/app`.
- **The landing page frames `/[locale]/preview`, not `/app`.** It renders
  the dashboard with fictional data, reads no session and calls no API.
  `/app` sends `frame-ancestors 'none'`; `/preview` sends
  `frame-ancestors 'self'`.
- **`AUTH_PAGES_ENABLED` stays a build-time switch, on purpose.**
  (Removed on 2026-12-11: the pages always show. See decision 0006.)
  - `next.config.ts` writes it into the build, so the prerendered
    `/login` and `/signup`, the landing page's header and the sign-in
    routes always agree.
  - Reading it at request time would buy nothing on Vercel, which
    applies a changed variable only to new deployments, and it would make
    the static landing page dynamic.
  - While it is off, the pages are 404 and `prompt=create` is ignored.
  - Zitadel's "Register allowed" setting is what actually decides
    whether anyone can create an account.
- **What is logged:** never a token, a code or anything about the
  person. Only which step failed and the error's kind, and the API's
  request ID.

## Checked

- Vitest, against a fake identity provider that signs real ID tokens
  (`web/src/lib/auth/testing.ts`):
  - the whole sign-in;
  - state, nonce and verifier mismatches;
  - refresh, including rotation and outages;
  - sign-out;
  - the proxy;
  - the API answers above.
- By hand (2026-11-30), on a production build of the web app with a
  fake API, and the identity provider unreachable:
  - signed-out redirects;
  - the problem pages in both languages;
  - framing headers;
  - sign-out's origin check;
  - `/v1/me` called with the bearer token and the name shown;
  - each 401 code;
  - the 12-hour limit;
  - retries when the API is down;
  - no token in the HTML.

## Not verified yet

- Nothing has run against a real Zitadel. The steps, and the things only
  a real instance can answer, are in `docs/runbooks/zitadel-web-app.md`:
  - that a PKCE web app gets a refresh token;
  - whether refresh tokens rotate;
  - that the hosted login shows French;
  - that sign-out returns to Writ without an ID token.

## Follow-ups

- **A local Zitadel** (0004's follow-up) would let the whole flow run in
  a test. The local instance now exists (decision 0033,
  `docs/runbooks/zitadel-local.md`); the web app allows a plain `http`
  issuer only on loopback (`discoveryOptions` in
  `web/src/lib/auth/oidc.ts`). An automated test against it is still to
  do.
- **Server actions and an ended session.** When `proxy.ts` sends a
  server action to sign in, the browser's fetch cannot follow the
  redirect to Zitadel. When the first server action under `/app` is
  added, answer it with an error that makes the page reload instead.
- **Signing out elsewhere.** Ending the Zitadel session in another tab or
  application does not end the Writ session until a refresh fails.
  Back-channel logout would close that gap.
- **If Zitadel rotates refresh tokens strictly** and users on several
  server instances are signed out by the race above, share refresh
  results across instances (Redis).
- **A confidential client** (`private_key_jwt`) instead of a public one,
  if the penetration test or Zitadel's guidance calls for it.
