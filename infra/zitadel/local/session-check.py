#!/usr/bin/env python3
"""Checks what Writ's own sign-in pages rely on in Zitadel's Session API,
against the local Zitadel (docs/proposals/own-sign-in.md, phase 0; decision
0069). With `make zitadel-up` and `make zitadel-seed` done, it signs in the
way the API's signin module will: as the login client (IAM_LOGIN_CLIENT),
through the Session API, finishing the web app's auth request with
CreateCallback. It checks:

  1. Force MFA is not enforced by CreateCallback: a session with only a
     password is accepted, and the ID token's amr then lacks "mfa".
  2. A password and an authenticator app code give "mfa" in amr.
  3. A passkey, asked for from a page on Writ's web app origin
     (http://localhost:3000, not Zitadel's), gives "mfa" in amr.
  4. Wrong passwords through the Session API count towards the lockout
     policy's maximum, and a locked user's right password is refused.
  5. The Session API tells an unknown login name (404) from a known one
     with a wrong password (400), even with "Ignore unknown usernames" on,
     so Writ's API must answer both alike itself.

It prints each result and exits 1 if any is not as decision 0069 records.
Force MFA, the lockout policy and "Ignore unknown usernames" are put back
as they were. Needs Playwright, as passkey-check.py does:

    /tmp/writ-passkey/bin/python infra/zitadel/local/session-check.py

Local and fictional only. Helpers are in zitadel_local.py.
"""
import json
import sys

from playwright.sync_api import sync_playwright

from zitadel_local import (GET, PASSWORD, WEB, Authorization, Client, claims, login_policy,
                           register_passkey, token, totp, user, virtual_authenticator,
                           web_client_id)

PASSWORD_USER = "session.password@example.ca"
TOTP_USER = "session.totp@example.ca"
PASSKEY_USER = "session.passkey@example.ca"
LOCKOUT_USER = "session.lockout@example.ca"
UNKNOWN_USER = "nobody.here@example.ca"
MAX_ATTEMPTS = 3


def finish(login, auth, session):
    """CreateCallback for the auth request with the session, then the tokens'
    amr, or the refusal."""
    if "sessionId" not in session:
        return {"callback": "no session", "error": session.get("message")}
    result = login.call("POST", f"/v2/oidc/auth_requests/{auth.auth_request()}", {
        "session": {"sessionId": session["sessionId"], "sessionToken": session["sessionToken"]}},
        fail=False)
    if "callbackUrl" not in result:
        return {"callback": "refused", "error": result.get("message")}
    tokens = auth.tokens(result["callbackUrl"])
    return {"callback": "accepted", "id_token_amr": claims(tokens["id_token"]).get("amr")}


def has_mfa(r):
    return r.get("callback") == "accepted" and "mfa" in (r.get("id_token_amr") or [])


def password_session(login, name, password=PASSWORD):
    return login.call("POST", "/v2/sessions", {"checks": {
        "user": {"loginName": name}, "password": {"password": password}}}, fail=False)


def check_password_only(admin, login, client_id):
    user(admin, PASSWORD_USER, "Session", "Password")
    session = password_session(login, PASSWORD_USER)
    return finish(login, Authorization(client_id), session)


def check_totp(admin, login, client_id):
    uid = user(admin, TOTP_USER, "Session", "Totp")
    admin.call("DELETE", f"/v2/users/{uid}/totp", fail=False)  # left by an earlier run
    secret = admin.call("POST", f"/v2/users/{uid}/totp")["secret"]
    admin.call("POST", f"/v2/users/{uid}/totp/verify", {"code": totp(secret)})
    session = password_session(login, TOTP_USER)
    # The enrolment code may not be used twice: wait for the next one.
    import time
    time.sleep(31 - time.time() % 30)
    session = login.call("PATCH", f"/v2/sessions/{session['sessionId']}", {
        "checks": {"totp": {"code": totp(secret)}}}) | {"sessionId": session["sessionId"]}
    return finish(login, Authorization(client_id), session)


def check_passkey(admin, login, client_id):
    uid = user(admin, PASSKEY_USER, "Session", "Passkey")
    with sync_playwright() as p:
        browser = p.chromium.launch()
        ctx = browser.new_context()
        page = ctx.new_page()
        virtual_authenticator(ctx, page)
        # A page on the web app's origin; the web app need not be running.
        page.route(WEB + "/**", lambda route: route.fulfill(status=200, content_type="text/html",
                                                          body="<title>Writ sign-in</title>"))
        page.goto(WEB + "/en/login")
        register_passkey(admin, page, uid)
        session = login.call("POST", "/v2/sessions", {
            "checks": {"user": {"loginName": PASSKEY_USER}},
            "challenges": {"webAuthN": {"domain": "localhost",
                                        "userVerificationRequirement": "USER_VERIFICATION_REQUIREMENT_REQUIRED"}}})
        options = session["challenges"]["webAuthN"]["publicKeyCredentialRequestOptions"]
        assertion = page.evaluate(GET, options)
        browser.close()
    checked = login.call("PATCH", f"/v2/sessions/{session['sessionId']}", {
        "checks": {"webAuthN": {"credentialAssertionData": assertion}}}, fail=False)
    if "sessionToken" not in checked:
        return {"callback": "not tried", "error": checked.get("message")}
    return finish(login, Authorization(client_id), checked | {"sessionId": session["sessionId"]})


def check_lockout(admin, login):
    uid = user(admin, LOCKOUT_USER, "Session", "Lockout")
    admin.call("POST", f"/v2/users/{uid}/unlock", fail=False)  # left by an earlier run
    before = admin.call("GET", "/admin/v1/policies/lockout")["policy"]
    admin.call("PUT", "/admin/v1/policies/password/lockout", {
        "maxPasswordAttempts": MAX_ATTEMPTS, "maxOtpAttempts": int(before.get("maxOtpAttempts", 0))})
    try:
        wrong = [password_session(login, LOCKOUT_USER, "Wrong-password-1!").get("message")
                 for _ in range(MAX_ATTEMPTS)]
        right = password_session(login, LOCKOUT_USER)
        state = admin.call("GET", f"/v2/users/{uid}")["user"]["state"]
    finally:
        admin.call("PUT", "/admin/v1/policies/password/lockout", {
            "maxPasswordAttempts": int(before.get("maxPasswordAttempts", 0)),
            "maxOtpAttempts": int(before.get("maxOtpAttempts", 0))})
        admin.call("POST", f"/v2/users/{uid}/unlock", fail=False)
    return {"wrong_password_errors": sorted(set(wrong)),
            "right_password_after": "accepted" if "sessionToken" in right else right.get("message"),
            "user_state": state}


def check_unknown(admin, login):
    user(admin, PASSWORD_USER, "Session", "Password")
    unknown = password_session(login, UNKNOWN_USER, "Wrong-password-1!")
    wrong = password_session(login, PASSWORD_USER, "Wrong-password-1!")
    return {"unknown": [unknown.get("error"), unknown.get("message")],
            "known_wrong_password": [wrong.get("error"), wrong.get("message")]}


def main():
    admin = Client(token("seed.pat"))
    login = Client(token("login-client.pat"))
    client_id = web_client_id(admin)
    before = login_policy(admin, forceMfa=True, ignoreUnknownUsernames=True)
    try:
        r = {
            "1 password only": check_password_only(admin, login, client_id),
            "2 password and authenticator app": check_totp(admin, login, client_id),
            "3 passkey from the web app's origin": check_passkey(admin, login, client_id),
            "4 lockout": check_lockout(admin, login),
            "5 unknown login name": check_unknown(admin, login),
        }
    finally:
        login_policy(admin, **before)

    for name, result in r.items():
        print(f"{name}: {json.dumps(result)}")
    lockout, unknown = r["4 lockout"], r["5 unknown login name"]
    expected = {
        "1": r["1 password only"].get("callback") == "accepted" and not has_mfa(r["1 password only"]),
        "2": has_mfa(r["2 password and authenticator app"]),
        "3": has_mfa(r["3 passkey from the web app's origin"]),
        "4": lockout["right_password_after"] != "accepted" and lockout["user_state"] == "USER_STATE_LOCKED",
        "5": unknown["unknown"][0] == 404 and unknown["known_wrong_password"][0] == 400,
    }
    wrong = [k for k, ok in expected.items() if not ok]
    print("As decision 0069 records." if not wrong else f"NOT as decision 0069 records: {', '.join(wrong)}.")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
