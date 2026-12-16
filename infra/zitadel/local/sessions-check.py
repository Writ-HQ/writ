#!/usr/bin/env python3
"""Checks the API's token introspection (decision 0069, "Signing out
everywhere") end to end against the local Zitadel. With `make zitadel-up`,
`make zitadel-seed` and the API running with the seed's
OIDC_INTROSPECTION_* lines and OIDC_REQUIRE_MFA=true,
OIDC_MFA_METHODS=mfa, it signs in through Zitadel's Session API as the
web app's sign-ins do and calls GET /v1/me with the tokens:

  1. A password alone (the local Zitadel does not force a second step)
     is refused with mfa_required: Zitadel's introspection says no "mfa".
  2. A password and an authenticator app code are accepted, and so is the
     token the refresh token gives.
  3. Once the user's logins are ended (users.sessions_ended_at, as a
     password reset sets it; here set in the local database), that login
     is refused with session_ended, refreshed tokens included, and a new
     sign-in is accepted.

It prints each result and exits 1 if any is not as expected. Local and
fictional only. Needs no browser:

    python3 infra/zitadel/local/sessions-check.py

API_URL defaults to http://localhost:8080.
"""
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from zitadel_local import API, PASSWORD, Authorization, Client, token, totp, user, web_client_id  # noqa: E402

API_URL = os.environ.get("API_URL", "http://localhost:8080")
if not API_URL.startswith(("http://localhost", "http://127.0.0.1")):
    sys.exit("sessions-check.py runs against a local API only.")

PASSWORD_USER = "sessions.password@example.ca"
TOTP_USER = "sessions.totp@example.ca"


class Offline(Authorization):
    """The web app's sign-in, with a refresh token."""

    def __init__(self, client_id):
        super().__init__(client_id)
        self.url = self.url.replace("scope=openid+profile+email", "scope=openid+profile+email+offline_access")


def me(access_token):
    """GET /v1/me: the status and the error code, if any."""
    req = urllib.request.Request(API_URL + "/v1/me", headers={"Authorization": "Bearer " + access_token})
    try:
        with urllib.request.urlopen(req) as r:
            return [r.status, None]
    except urllib.error.HTTPError as e:
        return [e.code, json.load(e).get("code")]


def refresh(client_id, refresh_token):
    body = urllib.parse.urlencode({"grant_type": "refresh_token", "refresh_token": refresh_token,
                                   "client_id": client_id}).encode()
    with urllib.request.urlopen(urllib.request.Request(API + "/oauth/v2/token", data=body)) as r:
        return json.load(r)


def signed_in(login, client_id, session):
    auth = Offline(client_id)
    done = login.call("POST", f"/v2/oidc/auth_requests/{auth.auth_request()}", {
        "session": {"sessionId": session["sessionId"], "sessionToken": session["sessionToken"]}})
    return auth.tokens(done["callbackUrl"])


def password_session(login, name):
    return login.call("POST", "/v2/sessions", {"checks": {
        "user": {"loginName": name}, "password": {"password": PASSWORD}}})


def totp_sign_in(admin, login, client_id, uid, secret):
    session = password_session(login, TOTP_USER)
    # A code may be used once: wait for the next one.
    time.sleep(31 - time.time() % 30)
    checked = login.call("PATCH", f"/v2/sessions/{session['sessionId']}", {"checks": {"totp": {"code": totp(secret)}}})
    return signed_in(login, client_id, checked | {"sessionId": session["sessionId"]})


def end_sessions(subject):
    """What a password reset does to Writ's side: users.sessions_ended_at."""
    subprocess.run(["docker", "compose", "exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "writ", "-qc",
                    f"UPDATE users SET sessions_ended_at = now() WHERE external_auth_id = '{int(subject)}'"],
                   check=True, capture_output=True)


def main():
    admin = Client(token("seed.pat"))
    login = Client(token("login-client.pat"))
    client_id = web_client_id(admin)
    r = {}

    user(admin, PASSWORD_USER, "Sessions", "Password")
    r["1 password alone"] = me(signed_in(login, client_id, password_session(login, PASSWORD_USER))["access_token"])

    uid = user(admin, TOTP_USER, "Sessions", "Totp")
    admin.call("DELETE", f"/v2/users/{uid}/totp", fail=False)  # left by an earlier run
    secret = admin.call("POST", f"/v2/users/{uid}/totp")["secret"]
    admin.call("POST", f"/v2/users/{uid}/totp/verify", {"code": totp(secret)})
    tokens = totp_sign_in(admin, login, client_id, uid, secret)
    refreshed = refresh(client_id, tokens["refresh_token"])
    # Only the refreshed token: Zitadel stops holding the first one valid
    # once it is refreshed.
    r["2 password and code"] = {"refreshed": me(refreshed["access_token"])}

    end_sessions(uid)
    again = refresh(client_id, refreshed["refresh_token"])
    r["3 after the logins were ended"] = {"refreshed before": me(refreshed["access_token"]),
                                          "refreshed after": me(again["access_token"]),
                                          "new sign-in": me(totp_sign_in(admin, login, client_id, uid, secret)["access_token"])}

    for name, result in r.items():
        print(f"{name}: {json.dumps(result)}")
    ended = r["3 after the logins were ended"]
    expected = {
        "1": r["1 password alone"] == [401, "mfa_required"],
        "2": r["2 password and code"]["refreshed"] == [200, None],
        "3": (ended["refreshed before"] == [401, "session_ended"] and ended["refreshed after"] == [401, "session_ended"]
              and ended["new sign-in"] == [200, None]),
    }
    wrong = [k for k, ok in expected.items() if not ok]
    print("As decision 0069 records." if not wrong else f"NOT as decision 0069 records: {', '.join(wrong)}.")
    sys.exit(1 if wrong else 0)


if __name__ == "__main__":
    main()
