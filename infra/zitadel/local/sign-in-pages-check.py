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
  6. With Force MFA, an account with only a password is offered a passkey,
     an authenticator app and a security key; adding an app (QR code and
     key on the page, Writ as its issuer) reaches the app.
  7. The same, adding a passkey: created, then used once, reaches the app.
  8. The same, adding a security key.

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
    page.goto(f"{WEB}/en")
    register_passkey(admin, page, uid)
    begin(page, email=PASSKEY_USER)
    return {"reached_app": reached_app(page)}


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
            r["6 adding an authenticator app"] = check_setup_app(admin, browser)
            r["7 adding a passkey"] = check_setup_key(admin, browser, "passkey")
            r["8 adding a security key"] = check_setup_key(admin, browser, "key")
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
    }
    wrong = [k for k, ok in expected.items() if not ok]
    print("As expected." if not wrong else f"NOT as expected: {', '.join(wrong)}.")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
