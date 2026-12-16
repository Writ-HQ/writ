# A local Zitadel for development

Developers sign in against a Zitadel on their own machine (decision 0033,
open question 4): the same version and the same Login V2 UI as staging
and production, with its own Postgres, and only fictional accounts. It
replaces Zitadel Cloud for development, and works when staging is off.

Defined in `docker-compose.yml` (profile `zitadel`). Needs Docker, `curl`
and `jq`. Nothing in it is a real secret: the masterkey, passwords and
cookie secret are development defaults for services bound to
`127.0.0.1`, overridable from `.env` (`ZITADEL_MASTERKEY`,
`ZITADEL_ADMIN_PASSWORD`, and so on). Never reuse them anywhere else.

| | |
|---|---|
| Zitadel (issuer, console, APIs) | `http://localhost:8180` (console at `/ui/console`) |
| Login V2 UI | `http://localhost:8181/ui/v2/login` |
| Its database | the `zitadel-db` container, not published to the host |
| Administrator | `admin@example.ca`, password `ZITADEL_ADMIN_PASSWORD` in `docker-compose.yml` |

The ports keep clear of Writ's API (8080) and web app (3000).

## Start it

```sh
make zitadel-up     # first start: init, setup, start; about a minute
make zitadel-seed   # once: the Writ project and its two applications
```

`zitadel-seed` (`infra/zitadel/local/seed.sh`) creates, as the `seed`
machine user the first setup made:

- the project **Writ**; its ID is `OIDC_AUDIENCE`;
- **Writ web (local)**: a web application with PKCE, development mode,
  JWT access tokens, redirect `http://localhost:3000/api/auth/callback`,
  sign-out back to `/en` and `/fr`;
- **Writ devtoken (local)**: a native application with the device code
  grant and JWT access tokens.

It prints the lines for `.env` (API and `make devtoken`) and
`web/.env.local` (web app):

```sh
OIDC_ISSUER=http://localhost:8180
OIDC_AUDIENCE=<project id>
OIDC_DEVTOKEN_CLIENT_ID=<client id>
# web/.env.local
OIDC_ISSUER=http://localhost:8180
OIDC_CLIENT_ID=<client id>
```

The API and the web app accept a plain `http` issuer only on
`localhost`. Running it again changes nothing.

## Use it

- Sign in at `http://localhost:3000/en/app` as `admin@example.ca`, or
  create fictional people in the console (Users → New), with addresses
  on `example.ca` and **email verified** ticked: Zitadel cannot send mail
  locally, and the API takes the address only when verified.
- `TOKEN=$(make -s devtoken)` signs in through the device flow.
- A second factor is not forced locally, so fictional accounts sign in
  with a password, and the web app needs `SIGNIN_REQUIRE_MFA=false`
  (the seed prints it; without it the web app refuses a sign-in with no
  second factor, decision 0069). To try the MFA flow, turn on Force MFA
  in the console (Default settings → Login behaviour) and remove that
  line.
- Registration is off, as in staging. Passkeys are allowed, as in
  staging.

## Passkeys and Force MFA

`infra/zitadel/local/passkey-check.py` checks that a passkey alone
satisfies Force MFA and that a password alone is asked for a second
factor (decision 0004). It turns Force MFA on for the run, makes two
fictional users, registers a passkey through a headless browser's
virtual authenticator, signs in three ways through the web app's PKCE
flow (the web app need not run) and exits 1 if Zitadel behaves
otherwise. It needs Playwright, kept out of the repo:

```sh
python3 -m venv /tmp/writ-passkey
/tmp/writ-passkey/bin/pip install playwright
/tmp/writ-passkey/bin/playwright install chromium
/tmp/writ-passkey/bin/python infra/zitadel/local/passkey-check.py
```

Run it after every Zitadel upgrade (infra/zitadel/release.json).

## What Writ's own sign-in relies on

`infra/zitadel/local/session-check.py` signs in the way the API's
`signin` module will (docs/proposals/own-sign-in.md): as the login
client, through the Session API, finishing the web app's auth request.
It checks the five facts decision 0069 records (Force MFA not enforced by
CreateCallback; amr for a password, an authenticator app and a passkey;
lockout; unknown login names) and exits 1 if one has changed. Run it with
the same Playwright as above, after every Zitadel upgrade:

```sh
/tmp/writ-passkey/bin/python infra/zitadel/local/session-check.py
```

`make zitadel-seed` also prints the API's `SIGNIN_*` lines (the login
container's own token, two fresh keys) and the web app's
`SIGNIN_CLIENT_KEY`. With them in `.env`, `make run` turns on the API's
sign-in operations (the log's `own_sign_in` is true), and
`infra/zitadel/local/signin-api-check.py` signs in through them: a
password alone, a password and an authenticator app, a passkey, an
unknown address and a wrong key. It exits 1 if any answer differs:

```sh
SIGNIN_CLIENT_KEY=<the API's value> /tmp/writ-passkey/bin/python \
    infra/zitadel/local/signin-api-check.py
```

CI runs these checks too ("Sign-in checks",
`.github/workflows/signin-checks.yml`): on pull requests that touch
sign-in, every night, and by hand from the Actions tab, with the API
started as a deployment with own sign-in would be (introspection and
`OIDC_REQUIRE_MFA`), then, with the worker and the web app, the browser
page and provider checks (decision 0069, "Checked in CI").

To use Writ's own sign-in pages, give the web app `SIGNIN_CLIENT_KEY`
too and run `python3 infra/zitadel/local/own-sign-in.py on`: it turns the
instance's "Login V2 required" off (while on, Zitadel ignores each
application's login setting), points the web application at
`http://localhost:3000`, and keeps the console and the devtoken app on
Zitadel's Login V2. `off` puts everything back on Zitadel's login. With
the API and the web app running, `sign-in-pages-check.py` signs in
through the pages in a browser: a password, an unknown address, an
authenticator app, a passkey, French, and adding each kind of second step
to an account that has none (a new fictional account each run), and
changing them in Settings, and a forgotten password. That last one needs
`make worker` too, with the API's `SIGNIN_STATE_KEY`, and the worker's
`MAIL_DIR` given to the script.

```sh
MAIL_DIR=<the worker's> /tmp/writ-passkey/bin/python \
    infra/zitadel/local/sign-in-pages-check.py
```

`providers-check.py` does the same for Google, Microsoft and Facebook
(phase 5), with a stand-in Facebook on this computer. Zitadel refuses to
call this computer, so the check needs it started with
`providers.compose.yml`, and put back afterwards: the commands are at the
top of the script.

## Stop, reset, upgrade

- `make zitadel-down` stops it; the accounts are kept.
- To start from nothing, remove its containers and volumes (Writ's own
  database is untouched):

  ```sh
  docker compose --profile zitadel rm -sf zitadel-login zitadel zitadel-db
  docker volume rm writ_zitadel-db-data writ_zitadel-bootstrap
  ```

  New accounts get new subject identifiers: reset Writ's local database
  too (`make db-down`, `docker volume rm writ_postgres-data`, `make db-up
  && make migrate`), or old `users` rows stay behind.
- Upgrades follow `infra/zitadel/release.json`: change the two image
  tags in `docker-compose.yml` in the same pull request, then
  `make zitadel-up` (setup runs again on start).

## Not yet run

This setup was written from Zitadel's compose files for v4.21.0 and has
not been started on a developer machine yet. On the first run, check and
note here: the login UI reaches Zitadel through `CUSTOM_REQUEST_HEADERS`
(`Host:localhost`), the seed script's management API calls succeed, and
the web app signs in end to end.
