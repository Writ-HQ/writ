#!/usr/bin/env python3
"""Checks, against the local Zitadel, whether Force MFA accepts a passkey alone.

The runbooks ask for this to be read from what Zitadel does, not from its
documentation (docs/runbooks/zitadel-local.md, "Passkeys and Force MFA").
With `make zitadel-up` and `make zitadel-seed` done, it:

  1. turns Force MFA on in the instance's login policy (and back off at
     the end, if it was off);
  2. makes two fictional users, if they are not there yet: one who will
     have a passkey and one who will not;
  3. registers a passkey for the first through a browser's virtual
     authenticator;
  4. runs the web app's sign-in (authorization code with PKCE, client
     "Writ web (local)") three times: with the passkey, with the password
     for the user who has a passkey, and with the password for the user
     who has none. It stops each at the web app's callback, which need
     not be running, and exchanges the code for tokens.

It prints where each sign-in ended, and the `amr` claim of the ID and
access tokens, and exits 1 if Zitadel did not do what docs/decisions/0004
says it does (a passkey alone gets through; a password alone is asked for
a second factor).

Needs Python 3 and Playwright, kept out of the repo:

    python3 -m venv /tmp/writ-passkey
    /tmp/writ-passkey/bin/pip install playwright
    /tmp/writ-passkey/bin/playwright install chromium
    /tmp/writ-passkey/bin/python infra/zitadel/local/passkey-check.py

Local and fictional only: it refuses any Zitadel but http://localhost.
Helpers are in zitadel_local.py.
"""
import json
import sys
import urllib.parse

from playwright.sync_api import sync_playwright

from zitadel_local import (LOGIN_UI, PASSWORD, WEB, Authorization, Client, claims, login_policy,
                           register_passkey, token, user, virtual_authenticator, web_client_id)

WITH_KEY = "passkey.check@example.ca"
WITHOUT_KEY = "password.check@example.ca"


def sign_in(page, client_id, login, use_passkey):
    """Runs the sign-in through Zitadel's Login V2 and returns where it ended."""
    auth = Authorization(client_id)
    landed = {}

    def at_callback(route):
        landed["url"] = route.request.url
        route.fulfill(status=200, body="callback reached")

    page.route(WEB + "/**", at_callback)
    page.goto(auth.url)
    page.wait_for_load_state("networkidle")
    page.locator("input").first.fill(login)
    page.keyboard.press("Enter")
    for _ in range(5):
        page.wait_for_load_state("networkidle")
        page.wait_for_timeout(1500)
        if "url" in landed:
            break
        if use_passkey:
            continue  # the virtual authenticator answers the prompt by itself
        if page.locator("input[type=password]").count():
            page.fill("input[type=password]", PASSWORD)
            page.keyboard.press("Enter")
        elif page.get_by_role("button", name="Use password").count():
            page.get_by_role("button", name="Use password").click()
        else:
            break
    page.unroute(WEB + "/**")

    if "url" not in landed:
        heading = page.locator("h1").first.inner_text() if page.locator("h1").count() else ""
        return {"ended": "login page", "page": urllib.parse.urlparse(page.url).path, "heading": heading}
    tokens = auth.tokens(landed["url"])
    access = claims(tokens["access_token"])
    return {"ended": "callback, with a code",
            "id_token_amr": claims(tokens["id_token"]).get("amr"),
            "access_token_amr": access.get("amr") if isinstance(access, dict) else access}


def main():
    admin = Client(token("seed.pat"))
    client_id = web_client_id(admin)
    before = login_policy(admin, forceMfa=True)
    try:
        passwordless = admin.call("GET", "/admin/v1/policies/login")["policy"].get("passwordlessType")
        print(f"Force MFA on (was {'on' if before['forceMfa'] else 'off'}); passkeys: {passwordless}")
        with_key = user(admin, WITH_KEY, "Passkey", "Check")
        user(admin, WITHOUT_KEY, "Password", "Check")
        with sync_playwright() as p:
            browser = p.chromium.launch()
            ctx = browser.new_context()
            page = ctx.new_page()
            virtual_authenticator(ctx, page)
            page.goto(LOGIN_UI)
            page.wait_for_load_state("networkidle")  # the login UI redirects first
            register_passkey(admin, page, with_key)
            results = {
                "passkey alone": sign_in(page, client_id, WITH_KEY, True),
                "password, user with a passkey": sign_in(
                    browser.new_context().new_page(), client_id, WITH_KEY, False),
                "password, user without a passkey": sign_in(
                    browser.new_context().new_page(), client_id, WITHOUT_KEY, False),
            }
            browser.close()
    finally:
        login_policy(admin, **before)

    for name, r in results.items():
        print(f"{name}: {json.dumps(r)}")
    expected = (results["passkey alone"]["ended"].startswith("callback")
                and all(r["ended"] == "login page" and r["page"].endswith("/mfa/set")
                        for n, r in results.items() if n.startswith("password")))
    print("As decision 0004 records." if expected else "NOT as decision 0004 records: update it.")
    sys.exit(0 if expected else 1)


if __name__ == "__main__":
    main()
