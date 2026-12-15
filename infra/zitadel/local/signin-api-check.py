#!/usr/bin/env python3
"""Checks the API's own sign-in operations (/v1/sign-in/*, decision 0069)
end to end against the local Zitadel. With `make zitadel-up`, `make
zitadel-seed` and the API running with the SIGNIN_* lines the seed
printed (`make run`), it signs in through the API as the web app's server
will, finishes Zitadel's auth request and reads the ID token:

  1. Without Force MFA, a password alone signs in (amr has no "mfa").
  2. With Force MFA, a password alone is refused (setup_required), and a
     password then an authenticator app code signs in with "mfa"; a wrong
     code first is wrong_code.
  3. With Force MFA, a passkey alone signs in with "mfa".
  4. An unknown address gets the same first step as a password account,
     and the same sign_in_failed as a wrong password.
  5. A wrong Writ-Sign-In-Key is 404.

It prints each result and exits 1 if any is not as expected. Force MFA
is put back as it was. Needs Playwright, as passkey-check.py does, and
SIGNIN_CLIENT_KEY in the environment (the API's value):

    SIGNIN_CLIENT_KEY=... /tmp/writ-passkey/bin/python \\
        infra/zitadel/local/signin-api-check.py

API_URL defaults to http://localhost:8080. Local and fictional only.
"""
import json
import os
import sys
import time
import urllib.error
import urllib.request

from playwright.sync_api import sync_playwright

from zitadel_local import (GET, PASSWORD, WEB, Authorization, Client, claims, login_policy,
                           register_passkey, token, totp, user, virtual_authenticator,
                           web_client_id)

API_URL = os.environ.get("API_URL", "http://localhost:8080")
KEY = os.environ.get("SIGNIN_CLIENT_KEY", "")
if not API_URL.startswith(("http://localhost", "http://127.0.0.1")):
    sys.exit("signin-api-check.py runs against a local API only.")

PASSWORD_USER = "signin.password@example.ca"
TOTP_USER = "signin.totp@example.ca"
PASSKEY_USER = "signin.passkey@example.ca"
UNKNOWN_USER = "nobody.signin@example.ca"


def api(op, body, key=None):
    """POST /v1/sign-in/<op>; the status and the body."""
    req = urllib.request.Request(f"{API_URL}/v1/sign-in/{op}", data=json.dumps(body).encode(), method="POST",
                                 headers={"Content-Type": "application/json",
                                          "Writ-Sign-In-Key": KEY if key is None else key,
                                          "Writ-Client-Address": "127.0.0.1"})
    try:
        with urllib.request.urlopen(req) as resp:
            return resp.status, json.load(resp)
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)


def finished(auth, status, body):
    """The ID token's amr once a step answers done."""
    if status != 200 or body.get("next") != "done":
        return {"status": status, "body": body}
    return {"done": True, "amr": claims(auth.tokens(body["callback_url"])["id_token"]).get("amr")}


def check_password_only(admin, client_id):
    user(admin, PASSWORD_USER, "Signin", "Password")
    auth = Authorization(client_id)
    _, first = api("start", {"auth_request_id": auth.auth_request(), "login_name": PASSWORD_USER})
    return {"first": first.get("next"), **finished(auth, *api("password", {"state": first["state"], "password": PASSWORD}))}


def check_totp(admin, client_id):
    uid = user(admin, TOTP_USER, "Signin", "Totp")
    admin.call("DELETE", f"/v2/users/{uid}/totp", fail=False)  # left by an earlier run
    secret = admin.call("POST", f"/v2/users/{uid}/totp")["secret"]
    admin.call("POST", f"/v2/users/{uid}/totp/verify", {"code": totp(secret)})
    alone = Authorization(client_id)
    _, first = api("start", {"auth_request_id": alone.auth_request(), "login_name": PASSWORD_USER})
    _, refused = api("password", {"state": first["state"], "password": PASSWORD})

    auth = Authorization(client_id)
    _, first = api("start", {"auth_request_id": auth.auth_request(), "login_name": TOTP_USER})
    _, code = api("password", {"state": first["state"], "password": PASSWORD})
    wrong_status, wrong = api("code", {"state": code["state"], "code": "000000"})
    # The enrolment code may not be used twice: wait for the next one.
    time.sleep(31 - time.time() % 30)
    result = finished(auth, *api("code", {"state": code["state"], "code": totp(secret)}))
    return {"password_alone": refused.get("next"), "after_password": code.get("next"),
            "wrong_code": [wrong_status, wrong.get("code")], **result}


def check_passkey(admin, client_id):
    uid = user(admin, PASSKEY_USER, "Signin", "Passkey")
    auth = Authorization(client_id)
    with sync_playwright() as p:
        browser = p.chromium.launch()
        ctx = browser.new_context()
        page = ctx.new_page()
        virtual_authenticator(ctx, page)
        page.route(WEB + "/**", lambda route: route.fulfill(status=200, content_type="text/html",
                                                          body="<title>Writ sign-in</title>"))
        page.goto(WEB + "/en/login")
        register_passkey(admin, page, uid)
        _, first = api("start", {"auth_request_id": auth.auth_request(), "login_name": PASSKEY_USER})
        # Every address is first asked for a password, with a passkey
        # challenge to use instead on a click (decision 0069).
        if first.get("next") != "password" or "webauthn_options" not in first:
            browser.close()
            return {"first": first}
        assertion = page.evaluate(GET, first["webauthn_options"])
        browser.close()
    return {"first": "password, or a passkey", **finished(auth, *api("passkey", {"state": first["state"], "credential": assertion}))}


def check_unknown(admin, client_id):
    user(admin, PASSWORD_USER, "Signin", "Password")
    out = {}
    for name in (UNKNOWN_USER, PASSWORD_USER):
        _, first = api("start", {"auth_request_id": Authorization(client_id).auth_request(), "login_name": name})
        status, wrong = api("password", {"state": first["state"], "password": "Wrong-password-1!"})
        out[name] = [first.get("next"), sorted(first), status, wrong.get("code")]
    return out


def main():
    if not KEY:
        sys.exit("Set SIGNIN_CLIENT_KEY to the API's value.")
    admin = Client(token("seed.pat"))
    client_id = web_client_id(admin)
    before = login_policy(admin, forceMfa=False)
    try:
        r = {"1 password, Force MFA off": check_password_only(admin, client_id)}
        login_policy(admin, forceMfa=True)
        r["2 password and authenticator app"] = check_totp(admin, client_id)
        r["3 passkey"] = check_passkey(admin, client_id)
        r["4 unknown address"] = check_unknown(admin, client_id)
        r["5 wrong key"] = api("start", {"auth_request_id": "x", "login_name": PASSWORD_USER}, key="wrong")[0]
    finally:
        login_policy(admin, **before)

    for name, result in r.items():
        print(f"{name}: {json.dumps(result)}")
    one, two, three, four = (r["1 password, Force MFA off"], r["2 password and authenticator app"],
                             r["3 passkey"], r["4 unknown address"])
    expected = {
        "1": one.get("done") and "mfa" not in (one.get("amr") or []),
        "2": two.get("password_alone") == "setup_required" and two.get("after_password") == "code"
             and two.get("wrong_code") == [400, "wrong_code"] and two.get("done") and "mfa" in two.get("amr", []),
        "3": three.get("done") and "mfa" in three.get("amr", []),
        "4": four[UNKNOWN_USER] == four[PASSWORD_USER] and four[UNKNOWN_USER][3] == "sign_in_failed",
        "5": r["5 wrong key"] == 404,
    }
    wrong = [k for k, ok in expected.items() if not ok]
    print("As expected." if not wrong else f"NOT as expected: {', '.join(wrong)}.")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
