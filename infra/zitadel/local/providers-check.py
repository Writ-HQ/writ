#!/usr/bin/env python3
"""Signs in through Writ's own sign-in pages with a provider, in a
browser, against the local Zitadel (decision 0069, phase 5). The provider
is a stand-in on this computer, added to Zitadel as "Facebook" (a generic
OAuth provider, as the real one is) and removed at the end. It checks:

  1. Facebook's account that is connected to nothing is asked what it is.
     Logging in to a Writ account (password and code) connects it.
  2. From then on Facebook and the code reach the app, with no password.
  3. Cancelling at Facebook goes back to the log-in page, which says so.
  4. The link Facebook sends the visitor back with does nothing in a
     browser that did not start it.
  5. An account cannot be created while "Register allowed" is off.
  6. With it on: a name, an emailed code (a wrong one, then the second one
     asked for) and a security key reach the app, and no account exists
     until the code. An address with an account is shown the same.
  7. That account has no password: Settings confirms with the security key
     and will not disconnect Facebook, its only first step.
  8. The first account disconnects Facebook in Settings; Facebook is then
     asked what it is again.
  9. In French, the pages speak French.
 10. With "External IDP allowed" off, no provider is offered.

It exits 1 if any is not as expected, and puts the login policy back. It
needs what sign-in-pages-check.py does (with the worker and MAIL_DIR),
port 8190 free, and a Zitadel that may call this computer, which is off
outside this check:

    docker compose -f docker-compose.yml \\
        -f infra/zitadel/local/providers.compose.yml \\
        --profile zitadel up -d --wait zitadel zitadel-login
    MAIL_DIR=... /tmp/writ-passkey/bin/python \\
        infra/zitadel/local/providers-check.py
    docker compose --profile zitadel up -d --wait zitadel zitadel-login

Local and fictional only.
"""
import http.server
import importlib
import json
import os
import re
import sys
import threading
import time
import urllib.parse

from playwright.sync_api import sync_playwright

from zitadel_local import PASSWORD, WEB, Client, login_policy, token, totp, user, virtual_authenticator

pages = importlib.import_module("sign-in-pages-check")
RUN = pages.RUN
CODE_EMAIL = "Your code to create"

# What the stand-in answers next: one of its accounts, or None to cancel.
signing_in = None
accounts = {}


class StandIn(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def answer(self, status, body, location=None):
        self.send_response(status)
        if location:
            self.send_header("Location", location)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(body).encode())

    def do_GET(self):
        url = urllib.parse.urlparse(self.path)
        q = dict(urllib.parse.parse_qsl(url.query))
        if url.path == "/authorize":
            back = {"code": signing_in} if signing_in else {"error": "access_denied"}
            self.answer(302, {}, q["redirect_uri"] + "?" + urllib.parse.urlencode({**back, "state": q["state"]}))
        else:
            self.answer(200, accounts[self.headers["Authorization"].split()[1]])

    def do_POST(self):
        form = dict(urllib.parse.parse_qsl(self.rfile.read(int(self.headers["Content-Length"])).decode()))
        self.answer(200, {"access_token": form["code"], "token_type": "Bearer", "expires_in": 3600})


def account(name):
    """A fictional account at the stand-in, which is asked for next."""
    global signing_in
    signing_in = f"{name}-{RUN}"
    accounts[signing_in] = {"id": signing_in, "name": "Robin Example", "first_name": "Robin",
                            "last_name": "Example", "email": f"{signing_in}@example.ca"}
    return signing_in


def add_stand_in(admin):
    idp = admin.call("POST", "/admin/v1/idps/oauth", {
        "name": "Facebook", "clientId": "stand-in", "clientSecret": "stand-in",
        "authorizationEndpoint": "http://localhost:8190/authorize",
        "tokenEndpoint": "http://host.docker.internal:8190/token",
        "userEndpoint": "http://host.docker.internal:8190/me",
        "scopes": ["email", "public_profile"], "idAttribute": "id",
        "providerOptions": {"isLinkingAllowed": True, "isCreationAllowed": True}})["id"]
    admin.call("POST", "/admin/v1/policies/login/idps", {"idpId": idp})
    return idp


def with_facebook(page, locale="en"):
    pages.begin(page, locale)
    page.click("[data-provider=facebook]")


def unlinked(page):
    return page.wait_for_selector("[data-provider-unlinked]", timeout=20000).inner_text()


def new_code():
    time.sleep(31 - time.time() % 30)  # a code may not be used twice


def give_code(page, secret):
    page.wait_for_selector("#code", timeout=15000)
    new_code()
    page.fill("#code", totp(secret))
    page.click("button[type=submit]")


def check_connect(browser, login, secret):
    account("robin")
    page = browser.new_context().new_page()
    with_facebook(page)
    out = {"said": unlinked(page).split("\n")[0]}
    page.click("button:has-text('I already have')")
    out["email"] = page.input_value("#provider-email")
    page.fill("#provider-email", login)
    page.click("button[type=submit]")
    page.fill("#password", PASSWORD)
    page.click("button[type=submit]")
    give_code(page, secret)
    out["reached_app"] = pages.reached_app(page)
    return out


def check_sign_in(browser, secret):
    page = browser.new_context().new_page()
    with_facebook(page)
    page.wait_for_selector("#code", timeout=20000)
    asked_password = page.locator("#password").count() > 0
    give_code(page, secret)
    return {"asked_password": asked_password, "reached_app": pages.reached_app(page)}


def check_cancel(browser):
    global signing_in
    kept, signing_in = signing_in, None
    page = browser.new_context().new_page()
    with_facebook(page)
    said = page.wait_for_selector("[data-sign-in-error], [data-provider-error]", timeout=20000).inner_text()
    signing_in = kept
    return {"said": said, "can_try_again": page.locator("[data-provider=facebook]").count() == 1}


def check_other_browser(browser):
    page = browser.new_context().new_page()
    found = []

    def take(route):
        found.append(route.request.url)
        route.fulfill(status=200, body="taken")
    page.route(re.compile(r"/login/provider\?"), take)
    with_facebook(page)
    page.wait_for_url(re.compile(r"/login/provider\?"), timeout=20000)
    other = browser.new_context().new_page()
    other.goto(found[0])
    return {"said": pages.alert(other), "has_token": "token=" in found[0]}


def check_closed(browser):
    account("jamie")
    page = browser.new_context().new_page()
    with_facebook(page)
    return {"said": unlinked(page), "can_create": page.locator("button:has-text('Create a Writ')").count()}


def ask_to_create(page, address):
    with_facebook(page)
    unlinked(page)
    page.click("button:has-text('Create a Writ')")
    prefilled = {f: page.input_value(f"#provider-{f}") for f in ("givenName", "familyName", "email")}
    page.fill("#provider-email", address)
    page.click("button[type=submit]")
    pages.agree_to_terms(page)
    said = page.wait_for_selector("[data-code-sent]", timeout=20000).inner_text().replace(address, "X")
    return prefilled, said


def code_from(address):
    return re.search(r"^(\d{6})\s*$", pages.mail_to(address, CODE_EMAIL), re.M).group(1)


def check_create(admin, page, browser, taken):
    who = account("sam")
    address = f"providers.{RUN}@example.ca"
    prefilled, said = ask_to_create(page, address)
    out = {"prefilled": prefilled == {"givenName": "Robin", "familyName": "Example", "email": f"{who}@example.ca"}}
    first = code_from(address)
    page.click("button:has-text('another')")
    for _ in range(30):
        second = code_from(address)
        if second != first:
            break
        time.sleep(0.5)
    page.wait_for_function("() => !document.querySelector('button[type=submit]').disabled")
    page.fill("#email-code", first)
    page.click("button[type=submit]")
    out["old_code"] = pages.alert(page)
    out["exists_before_code"] = pages.exists(admin, address)
    page.fill("#email-code", second)
    page.click("button[type=submit]")
    page.click("ul button:has-text('security key')")
    page.click("button:has-text('Add my security key')")
    out["reached_app"] = pages.reached_app(page)

    account("pat")
    other = browser.new_context().new_page()
    _, said_again = ask_to_create(other, taken)
    pages.mail_to(taken, "You already have a Writ account")
    out["same"] = said == said_again
    return out


def check_no_password(page):
    """Settings for the account just made, in the browser with its key."""
    page.goto(f"{WEB}/en/app/settings/sign-in")
    pages.settled(page, "provider", 1)
    listed = page.inner_text("[data-method=provider] li").split("\n")[0]
    pages.remove(page, "provider")
    page.click("[role=dialog] button:has-text('Use my security key')")
    page.wait_for_selector("[data-methods-error]", timeout=20000)
    return {"listed": listed.startswith("Facebook ("), "said": page.inner_text("[data-methods-error]"),
            "asked_password": page.locator("input[name=password]").count()}


def check_disconnect(browser, secret):
    global signing_in
    signing_in = f"robin-{RUN}"
    page = browser.new_context().new_page()
    with_facebook(page)
    give_code(page, secret)
    pages.reached_app(page)
    page.goto(f"{WEB}/en/app/settings/sign-in")
    pages.settled(page, "provider", 1)
    pages.remove(page, "provider")
    page.fill("[role=dialog] input[name=password]", PASSWORD)
    page.click("[role=dialog] button[type=submit]")
    page.wait_for_selector("[role=dialog] input[name=code]", timeout=15000)
    new_code()
    page.fill("[role=dialog] input[name=code]", totp(secret))
    page.click("[role=dialog] button[type=submit]")
    page.wait_for_function("() => !document.querySelector('[data-method=provider]')", timeout=20000)
    again = browser.new_context().new_page()
    with_facebook(again)
    return {"then": unlinked(again).split("\n")[0]}


def check_french(browser):
    page = browser.new_context(locale="fr-CA").new_page()
    pages.begin(page, "fr")
    button = page.inner_text("[data-provider=facebook]")
    page.click("[data-provider=facebook]")
    return {"button": button, "said": unlinked(page).split("\n")[0]}


def check_not_allowed(browser):
    page = browser.new_context().new_page()
    pages.begin(page)
    page.wait_for_selector("#email", timeout=15000)
    return {"offered": page.locator("[data-provider]").count()}


def main():
    if not os.path.isdir(pages.MAIL_DIR):
        sys.exit("Set MAIL_DIR to the worker's.")
    server = http.server.ThreadingHTTPServer(("0.0.0.0", 8190), StandIn)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    admin = Client(token("seed.pat"))
    login = f"providers.existing.{RUN}@example.ca"
    uid = user(admin, login, "Robin", "Example")
    secret = admin.call("POST", f"/v2/users/{uid}/totp")["secret"]
    admin.call("POST", f"/v2/users/{uid}/totp/verify", {"code": totp(secret)})
    before = login_policy(admin, forceMfa=True, allowExternalIdp=True, allowRegister=False)
    idp = add_stand_in(admin)
    r = {}
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch()
            r["1 connecting"] = check_connect(browser, login, secret)
            r["2 signing in"] = check_sign_in(browser, secret)
            r["3 cancelling"] = check_cancel(browser)
            r["4 another browser"] = check_other_browser(browser)
            r["5 sign-up closed"] = check_closed(browser)
            login_policy(admin, allowRegister=True)
            ctx = browser.new_context()
            page = ctx.new_page()
            virtual_authenticator(ctx, page, usb=True)
            r["6 creating an account"] = check_create(admin, page, browser, login)
            r["7 no password"] = check_no_password(page)
            r["8 disconnecting"] = check_disconnect(browser, secret)
            r["9 French"] = check_french(browser)
            login_policy(admin, allowExternalIdp=False)
            r["10 not allowed"] = check_not_allowed(browser)
            browser.close()
    finally:
        for name, result in r.items():
            print(f"{name}: {json.dumps(result, ensure_ascii=False)}")
        login_policy(admin, **before)
        admin.call("DELETE", f"/admin/v1/idps/templates/{idp}")

    not_connected = "Your Facebook account isn't connected to Writ yet."
    closed = r["5 sign-up closed"]
    expected = {
        "1": r["1 connecting"] == {"said": not_connected, "email": f"robin-{RUN}@example.ca", "reached_app": True},
        "2": r["2 signing in"] == {"asked_password": False, "reached_app": True},
        "3": r["3 cancelling"] == {"can_try_again": True,
                                   "said": "That didn't work, or you cancelled. Try again, or log in another way."},
        "4": r["4 another browser"] == {"has_token": True, "said": "That took too long. Start again with your email address."},
        "5": "not taking new accounts" in closed["said"] and closed["can_create"] == 0,
        "6": r["6 creating an account"] == {
            "prefilled": True, "old_code": "That code is not right. Check the newest email and try again.",
            "exists_before_code": False, "reached_app": True, "same": True},
        "7": r["7 no password"] == {
            "listed": True, "asked_password": 0,
            "said": "You can’t remove this: you couldn’t log in without it. Add another way to log in first."},
        "8": r["8 disconnecting"] == {"then": not_connected},
        "9": r["9 French"] == {"button": "Continuer avec Facebook",
                               "said": "Votre compte Facebook n'est pas encore associé à Writ."},
        "10": r["10 not allowed"] == {"offered": 0},
    }
    wrong = [k for k, ok in expected.items() if not ok]
    print("As expected." if not wrong else f"NOT as expected: {', '.join(wrong)}.")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
