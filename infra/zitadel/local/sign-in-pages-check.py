#!/usr/bin/env python3
"""Signs in through Writ's own sign-in pages in a browser, against the
local Zitadel (decision 0069). With `make zitadel-up`, `make zitadel-seed`,
`own-sign-in.py on`, the API (`make run`) and the web app (`npm --prefix
web run dev`) running with the SIGNIN_* settings the seed printed, it
starts at the web app's Log in button and checks:

  1. Without Force MFA, an email and a password reach the app.
  2. An unknown address is asked for a password, then told the email or
     the password is not right, as a wrong password is.
  3. With Force MFA, a password then a wrong code is refused on the page,
     and the right authenticator app code reaches the app.
  4. With Force MFA, a passkey alone reaches the app: offered on the
     password step, as it is to every address, and asked for on a click.
  5. In French, the pages speak French.
  6. With Force MFA, an account with only a password is offered a passkey,
     an authenticator app and a security key; adding an app (QR code and
     key on the page, Writ as its issuer) reaches the app.
  7. The same, adding a passkey: created, then used once, reaches the app.
  8. The same, adding a security key.
  9. In Settings, "Your sign-in" asks for the password and a code before
     it adds a passkey, then no more: the app is removed, the passkey is
     kept as the last way in, and goes once a security key is added.
 10. "Forgot your password?" says the same for an address with an account
     and one without. The emailed link (read from the files the worker
     writes in MAIL_DIR) refuses a short password, sets a new one, works
     once and signs nobody in; the new password then signs in and the old
     one does not, and a second email says the password changed. Needs
     `make worker`, with the API's SIGNIN_STATE_KEY, and MAIL_DIR here.
 11. "Create an account" is refused while Zitadel's "Register allowed"
     is off. With it on: a name and an email, a wrong code then the
     emailed one, two passwords that differ and one too short, then a
     good one and an authenticator app reach the app. No account exists
     until then. An address that has an account is shown the same, and
     its email says to log in. In French, the email starts in French.
     Needs the worker too.

It prints each result and exits 1 if any is not as expected. Force MFA is
put back as it was. Needs Playwright, as passkey-check.py does:

    MAIL_DIR=... /tmp/writ-passkey/bin/python \\
        infra/zitadel/local/sign-in-pages-check.py

Local and fictional only.
"""
import email
import email.policy
import json
import os
import pathlib
import re
import sys
import time

from playwright.sync_api import sync_playwright

from zitadel_local import (PASSWORD, WEB, Client, login_policy, register_passkey, token, totp, user,
                           virtual_authenticator)

PASSWORD_USER = "pages.password@example.ca"
TOTP_USER = "pages.totp@example.ca"
PASSKEY_USER = "pages.passkey@example.ca"
UNKNOWN_USER = "nobody.pages@example.ca"
APP = re.compile(r"/(en|fr)/app(/|$|\?)")
MAIL_DIR = os.environ.get("MAIL_DIR", "")
# A new account each run for the set-up checks, which give it a second step.
RUN = int(time.time())


def begin(page, locale="en", email=None):
    """From the Log in button to Writ's email step, then the email."""
    page.goto(f"{WEB}/api/auth/login?locale={locale}")
    page.wait_for_url(re.compile(rf"/{locale}/login\?authRequest="), timeout=20000)
    if email:
        page.fill("#email", email)
        page.click("button[type=submit]")


def alert(page):
    page.wait_for_selector("[data-sign-in-error]", timeout=15000)
    return page.inner_text("[data-sign-in-error]")


def reached_app(page):
    try:
        page.wait_for_url(APP, timeout=20000)
        return True
    except Exception:
        return page.url


def check_password(browser):
    page = browser.new_context().new_page()
    begin(page, email=PASSWORD_USER)
    page.fill("#password", PASSWORD)
    page.click("button[type=submit]")
    return {"reached_app": reached_app(page)}


def check_unknown(browser):
    out = {}
    for name in (UNKNOWN_USER, PASSWORD_USER):
        page = browser.new_context().new_page()
        begin(page, email=name)
        page.fill("#password", "Wrong-password-1!")
        page.click("button[type=submit]")
        out[name] = alert(page)
    return out


def check_totp(admin, browser):
    uid = user(admin, TOTP_USER, "Pages", "Totp")
    admin.call("DELETE", f"/v2/users/{uid}/totp", fail=False)  # left by an earlier run
    secret = admin.call("POST", f"/v2/users/{uid}/totp")["secret"]
    admin.call("POST", f"/v2/users/{uid}/totp/verify", {"code": totp(secret)})
    page = browser.new_context().new_page()
    begin(page, email=TOTP_USER)
    page.fill("#password", PASSWORD)
    page.click("button[type=submit]")
    page.wait_for_selector("#code", timeout=15000)
    page.fill("#code", "000000")
    page.click("button[type=submit]")
    wrong = alert(page)
    # The enrolment code may not be used twice: wait for the next one.
    time.sleep(31 - time.time() % 30)
    page.fill("#code", totp(secret))
    page.click("button[type=submit]")
    return {"wrong_code": wrong, "reached_app": reached_app(page)}


def check_passkey(admin, browser):
    uid = user(admin, PASSKEY_USER, "Pages", "Passkey")
    ctx = browser.new_context()
    page = ctx.new_page()
    virtual_authenticator(ctx, page)
    logins = []
    page.on("request", lambda r: "/api/auth/" in r.url and logins.append(
        f"{r.method} {r.url.split('?')[0].replace(WEB, '')} from {(r.headers.get('referer') or '-').split('?')[0].replace(WEB, '')} {r.resource_type}"))
    page.goto(f"{WEB}/en")
    register_passkey(admin, page, uid)
    begin(page, email=PASSKEY_USER)
    # Offered on the password step to every address (decision 0069).
    page.click("button:has-text('Use a passkey instead')")
    return {"reached_app": reached_app(page), "logins": logins}


def setup_user(admin, kind):
    login = f"pages.setup.{kind}.{RUN}@example.ca"
    user(admin, login, "Pages", "Setup")
    return login


def offered(page, login):
    begin(page, email=login)
    page.fill("#password", PASSWORD)
    page.click("button[type=submit]")
    page.wait_for_selector("ul button", timeout=15000)
    return [b.inner_text().split("\n")[0] for b in page.query_selector_all("ul button")]


def check_setup_app(admin, browser):
    login = setup_user(admin, "app")
    page = browser.new_context().new_page()
    methods = offered(page, login)
    page.click("ul button:has-text('authenticator app')")
    page.wait_for_selector("[data-totp-secret]", timeout=15000)
    secret = page.inner_text("[data-totp-secret]").strip()
    qr = page.get_attribute("img[src^='data:image/svg+xml']", "src") is not None
    page.fill("#setup-code", totp(secret))
    page.click("button[type=submit]")
    # The issuer an app shows: Zitadel's otpauth link for an account that
    # has no app yet (ZITADEL_SYSTEMDEFAULTS_MULTIFACTORS_OTP_ISSUER).
    other = user(admin, f"pages.setup.issuer.{RUN}@example.ca", "Pages", "Issuer")
    uri = admin.call("POST", f"/v2/users/{other}/totp")["uri"]
    return {"offered": methods, "qr_code": qr, "issuer_writ": "issuer=Writ" in uri,
            "reached_app": reached_app(page)}


def check_setup_key(admin, browser, kind):
    login = setup_user(admin, kind)
    ctx = browser.new_context()
    page = ctx.new_page()
    virtual_authenticator(ctx, page)
    offered(page, login)
    page.click(f"ul button:has-text('{'passkey' if kind == 'passkey' else 'security key'}')")
    page.click(f"button:has-text('{'Create my passkey' if kind == 'passkey' else 'Add my security key'}')")
    return {"reached_app": reached_app(page)}


def rows(page, method):
    return page.locator(f"[data-method={method}] li").count()


def settled(page, method, count):
    page.wait_for_function(
        "([m, n]) => document.querySelectorAll(`[data-method=${m}] li`).length === n", arg=[method, count], timeout=20000)


def remove(page, method):
    page.click(f"[data-method={method}] li button:has-text('Remove')")
    page.click("[role=alertdialog] button:text-is('Remove')")


def check_settings(admin, browser):
    login = setup_user(admin, "settings")
    ctx = browser.new_context()
    page = ctx.new_page()
    virtual_authenticator(ctx, page)
    offered(page, login)
    page.click("ul button:has-text('authenticator app')")
    page.wait_for_selector("[data-totp-secret]", timeout=15000)
    secret = page.inner_text("[data-totp-secret]").strip()
    page.fill("#setup-code", totp(secret))
    page.click("button[type=submit]")
    reached_app(page)
    page.goto(f"{WEB}/en/app/settings/sign-in")
    settled(page, "authenticator_app", 1)

    page.click("button:has-text('Add a passkey')")
    page.fill("[role=dialog] input[name=password]", "Wrong-password-1!")
    page.click("[role=dialog] button[type=submit]")
    page.wait_for_selector("[role=dialog] [data-methods-error]", timeout=15000)
    wrong = page.inner_text("[role=dialog] [data-methods-error]")
    page.fill("[role=dialog] input[name=password]", PASSWORD)
    page.click("[role=dialog] button[type=submit]")
    page.wait_for_selector("[role=dialog] input[name=code]", timeout=15000)
    time.sleep(31 - time.time() % 30)  # the code that added the app is used
    page.fill("[role=dialog] input[name=code]", totp(secret))
    page.click("[role=dialog] button[type=submit]")
    page.click("[role=dialog] button:has-text('Create my passkey')")
    settled(page, "passkey", 1)

    remove(page, "authenticator_app")
    settled(page, "authenticator_app", 0)
    asked_again = page.locator("[role=dialog]").count() > 0
    remove(page, "passkey")
    page.wait_for_selector("[data-methods-error]", timeout=15000)
    last = page.inner_text("[data-methods-error]")
    kept = rows(page, "passkey")
    # A key cannot join the passkey's authenticator: use a second one.
    virtual_authenticator(ctx, page, usb=True)
    page.click("button:has-text('Add a security key')")
    page.click("[role=dialog] button:has-text('Add my security key')")
    settled(page, "security_key", 1)
    remove(page, "passkey")
    settled(page, "passkey", 0)
    return {"wrong": wrong, "asked_again": asked_again, "last": last, "kept": kept,
            "keys": rows(page, "security_key")}


def mail_to(address, subject):
    """The text of the newest email to the address with this in its
    subject, once the worker has written it."""
    for _ in range(40):
        for path in sorted(pathlib.Path(MAIL_DIR).glob("*.eml"), key=os.path.getmtime, reverse=True):
            m = email.message_from_bytes(path.read_bytes(), policy=email.policy.default)
            if m["To"].strip("<>") == address and subject in m["Subject"]:
                return m.get_body(("plain",)).get_content()
        time.sleep(0.5)
    sys.exit(f"No email '{subject}' came: is the worker running with MAIL_DIR={MAIL_DIR}?")


def check_reset(admin, browser):
    login = f"pages.reset.{RUN}@example.ca"
    user(admin, login, "Pages", "Reset")
    said = []
    for address in (login, UNKNOWN_USER):
        page = browser.new_context().new_page()
        begin(page, email=address)
        page.click("a:has-text('Forgot your password?')")
        page.wait_for_url(re.compile(r"/en/forgot-password$"), timeout=15000)
        page.fill("#email", address)
        page.click("button[type=submit]")
        said.append(page.wait_for_selector("[data-reset-sent]", timeout=15000).inner_text())
    link = re.search(r"http\S+/en/reset-password#\S+", mail_to(login, "Choose a new Writ password")).group()

    new = "Another-check-2!"
    page = browser.new_context().new_page()

    def choose(password, again=None):
        page.fill("#password", password)
        page.fill("#again", again or password)
        page.click("button[type=submit]")

    page.goto(link)
    page.wait_for_selector("#password", timeout=15000)
    out = {"same": said[0] == said[1], "token_in_address": "#" in page.url}
    choose(new, "Another-check-3!")
    out["mismatch"] = page.wait_for_selector("[data-reset-error]", timeout=15000).inner_text()
    choose("alllowercase")
    page.wait_for_selector("[data-reset-error]:has-text('missing something')", timeout=15000)
    choose(new)
    page.wait_for_selector("[data-reset-done]", timeout=15000)
    page.goto(f"{WEB}/en/app")
    out["signed_in"] = bool(APP.search(page.url))
    # The same link again.
    page = browser.new_context().new_page()
    page.goto(link)
    page.wait_for_selector("#password", timeout=15000)
    choose("Another-check-4!")
    out["again"] = page.wait_for_selector("[data-reset-expired]", timeout=15000).inner_text()
    mail_to(login, "Your Writ password was changed")

    page = browser.new_context().new_page()
    begin(page, email=login)
    page.fill("#password", PASSWORD)
    page.click("button[type=submit]")
    out["old"] = alert(page)
    page.fill("#password", new)
    page.click("button[type=submit]")
    page.wait_for_selector("ul button", timeout=15000)  # Force MFA: add a second step
    out["new"] = True
    return out


def sign_up(browser, address, locale="en"):
    """From the sign-up page to the emailed code."""
    page = browser.new_context().new_page()
    page.goto(f"{WEB}/{locale}/signup")
    page.click("a[href*='screen=signup']")
    page.wait_for_url(re.compile(rf"/{locale}/signup\?authRequest="), timeout=20000)
    page.wait_for_selector("#givenName, [data-sign-up-closed]", timeout=15000)
    if page.query_selector("[data-sign-up-closed]"):
        return page, page.inner_text("[data-sign-up-closed]")
    page.fill("#givenName", "Robin")
    page.fill("#familyName", "Example")
    page.fill("#email", address)
    page.click("button[type=submit]")
    agree_to_terms(page)
    return page, page.wait_for_selector("[data-code-sent]", timeout=15000).inner_text().replace(address, "X")


def agree_to_terms(page):
    """The terms window that opens before the first code is sent (decision 0074)."""
    page.wait_for_selector("[data-terms-agree]", timeout=15000)
    page.check("[data-terms-agree]")
    page.click("[data-terms-continue]")


def exists(admin, address):
    q = {"queries": [{"loginNameQuery": {"loginName": address}}]}
    return bool(admin.call("POST", "/v2/users", q).get("result"))


def check_sign_up(admin, browser):
    login = f"pages.signup.{RUN}@example.ca"
    _, closed = sign_up(browser, login)
    out = {"closed": closed}
    before = login_policy(admin, allowRegister=True)
    try:
        page, said = sign_up(browser, login)
        code = re.search(r"^(\d{6})\s*$", mail_to(login, "Your code to create"), re.M).group(1)
        out["exists_before_code"] = exists(admin, login)

        def error(text):
            page.wait_for_selector(f"[data-sign-up-error]:has-text('{text}')", timeout=15000)

        def choose(password, again=None):
            page.fill("#password", password)
            page.fill("#again", again or password)
            page.click("button[type=submit]")

        page.fill("#code", "000000" if code != "000000" else "000001")
        page.click("button[type=submit]")
        error("not right")
        page.fill("#code", code)
        page.click("button[type=submit]")
        page.wait_for_selector("#password", timeout=15000)
        out["exists_before_password"] = exists(admin, login)
        choose(PASSWORD, "Another-check-3!")
        error("not the same")
        choose("alllowercase")
        error("missing something")
        choose(PASSWORD)
        page.wait_for_selector("ul button", timeout=15000)
        page.click("ul button:has-text('authenticator app')")
        page.wait_for_selector("[data-totp-secret]", timeout=15000)
        page.fill("#setup-code", totp(page.inner_text("[data-totp-secret]").strip()))
        page.click("button[type=submit]")
        out["reached_app"] = reached_app(page)

        page, said_again = sign_up(browser, login)
        mail_to(login, "You already have a Writ account")
        out["same"] = said == said_again
        page.fill("#code", "123456")
        page.click("button[type=submit]")
        error("not right")

        french = f"pages.signup.fr.{RUN}@example.ca"
        sign_up(browser, french, "fr")
        out["french"] = mail_to(french, "Votre code").startswith("Bonjour")
    finally:
        login_policy(admin, **before)
    return out


def check_french(browser):
    page = browser.new_context(locale="fr-CA").new_page()
    begin(page, locale="fr")
    label = page.inner_text("label[for=email]")
    page.fill("#email", UNKNOWN_USER)
    page.click("button[type=submit]")
    page.wait_for_selector("#password", timeout=15000)
    return {"email_label": label, "password_label": page.inner_text("label[for=password]")}


def main():
    if not os.path.isdir(MAIL_DIR):
        sys.exit("Set MAIL_DIR to the worker's.")
    admin = Client(token("seed.pat"))
    user(admin, PASSWORD_USER, "Pages", "Password")
    before = login_policy(admin, forceMfa=False)
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch()
            r = {"1 password, Force MFA off": check_password(browser),
                 "2 unknown address": check_unknown(browser)}
            login_policy(admin, forceMfa=True)
            r["3 password and authenticator app"] = check_totp(admin, browser)
            r["4 passkey"] = check_passkey(admin, browser)
            r["5 French"] = check_french(browser)
            r["6 adding an authenticator app"] = check_setup_app(admin, browser)
            r["7 adding a passkey"] = check_setup_key(admin, browser, "passkey")
            r["8 adding a security key"] = check_setup_key(admin, browser, "key")
            r["9 sign-in methods in Settings"] = check_settings(admin, browser)
            r["10 a forgotten password"] = check_reset(admin, browser)
            r["11 creating an account"] = check_sign_up(admin, browser)
            browser.close()
    finally:
        login_policy(admin, **before)

    for name, result in r.items():
        print(f"{name}: {json.dumps(result, ensure_ascii=False)}")
    unknown = r["2 unknown address"]
    expected = {
        "1": r["1 password, Force MFA off"]["reached_app"] is True,
        "2": unknown[UNKNOWN_USER] == unknown[PASSWORD_USER] and "not right" in unknown[UNKNOWN_USER],
        "3": "not right" in r["3 password and authenticator app"]["wrong_code"]
             and r["3 password and authenticator app"]["reached_app"] is True,
        "4": r["4 passkey"]["reached_app"] is True,
        "5": r["5 French"] == {"email_label": "Adresse courriel", "password_label": "Mot de passe"},
        "6": r["6 adding an authenticator app"] == {
            "offered": ["A passkey", "An authenticator app", "A security key"],
            "qr_code": True, "issuer_writ": True, "reached_app": True},
        "7": r["7 adding a passkey"]["reached_app"] is True,
        "8": r["8 adding a security key"]["reached_app"] is True,
        "9": r["9 sign-in methods in Settings"] == {
            "wrong": "That didn’t match. Try again.", "asked_again": False,
            "last": "You can’t remove this: you couldn’t log in without it. Add another way to log in first.",
            "kept": 1, "keys": 1},
        "10": r["10 a forgotten password"] == {
            "same": True, "token_in_address": False, "mismatch": "The two passwords are not the same.",
            "signed_in": False,
            "again": "This link no longer works. It may be too old, already used, or replaced by a newer one.",
            "old": "The email address or the password is not right.", "new": True},
        "11": r["11 creating an account"] == {
            "closed": "Writ is not taking new accounts right now. If you were invited, open the link in your invitation, then choose “Create an account”.",
            "exists_before_code": False, "exists_before_password": False, "reached_app": True, "same": True, "french": True},
    }
    wrong = [k for k, ok in expected.items() if not ok]
    print("As expected." if not wrong else f"NOT as expected: {', '.join(wrong)}.")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
