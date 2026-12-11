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
  4. With Force MFA, a passkey alone reaches the app: the browser is asked
     for it as soon as the email is in.
  5. In French, the pages speak French.

It prints each result and exits 1 if any is not as expected. Force MFA is
put back as it was. Needs Playwright, as passkey-check.py does:

    /tmp/writ-passkey/bin/python infra/zitadel/local/sign-in-pages-check.py

Local and fictional only.
"""
import json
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
    page.goto(f"{WEB}/en")
    register_passkey(admin, page, uid)
    begin(page, email=PASSKEY_USER)
    return {"reached_app": reached_app(page)}


def check_french(browser):
    page = browser.new_context(locale="fr-CA").new_page()
    begin(page, locale="fr")
    label = page.inner_text("label[for=email]")
    page.fill("#email", UNKNOWN_USER)
    page.click("button[type=submit]")
    page.wait_for_selector("#password", timeout=15000)
    return {"email_label": label, "password_label": page.inner_text("label[for=password]")}


def main():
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
    }
    wrong = [k for k, ok in expected.items() if not ok]
    print("As expected." if not wrong else f"NOT as expected: {', '.join(wrong)}.")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
