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
