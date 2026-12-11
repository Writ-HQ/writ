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
"""
import base64
import hashlib
import json
import os
import secrets
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright

API = os.environ.get("ZITADEL_URL", "http://localhost:8180")
LOGIN_UI = os.environ.get("ZITADEL_LOGIN_URL", "http://localhost:8181/ui/v2/login/")
WEB = os.environ.get("APP_URL", "http://localhost:3000")
REDIRECT = WEB + "/api/auth/callback"
PASSWORD = "Passkey-check-1!"
WITH_KEY = "passkey.check@example.ca"
WITHOUT_KEY = "password.check@example.ca"

if not API.startswith("http://localhost"):
    sys.exit("passkey-check.py runs against the local Zitadel only.")

PAT = subprocess.run(
    ["docker", "compose", "--profile", "zitadel", "exec", "-T", "zitadel-login",
     "cat", "/zitadel/bootstrap/seed.pat"],
    check=True, capture_output=True, text=True).stdout.strip()


def call(method, path, body=None):
    data = None if method == "GET" else json.dumps(body or {}).encode()
    req = urllib.request.Request(API + path, method=method, data=data, headers={
        "Authorization": "Bearer " + PAT, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req) as r:
            return json.load(r)
    except urllib.error.HTTPError as e:
        sys.exit(f"{method} {path}: {e.code} {e.read().decode()}")


def b64u(b):
    return base64.urlsafe_b64encode(b).rstrip(b"=").decode()


def claims(jwt):
    if jwt.count(".") != 2:
        return "opaque"
    part = jwt.split(".")[1]
    return json.loads(base64.urlsafe_b64decode(part + "=" * (-len(part) % 4)))


def web_client_id():
    projects = call("POST", "/management/v1/projects/_search", {"queries": [
        {"nameQuery": {"name": "Writ", "method": "TEXT_QUERY_METHOD_EQUALS"}}]})
    if not projects.get("result"):
        sys.exit("No project Writ: run make zitadel-seed first.")
    apps = call("POST", f"/management/v1/projects/{projects['result'][0]['id']}/apps/_search")
    for a in apps.get("result", []):
        if a["name"] == "Writ web (local)":
            return a["oidcConfig"]["clientId"]
    sys.exit("No application 'Writ web (local)': run make zitadel-seed first.")


def user(login, given, family):
    found = call("POST", "/v2/users", {"queries": [
        {"userNameQuery": {"userName": login, "method": "TEXT_QUERY_METHOD_EQUALS"}}]})
    if found.get("result"):
        return found["result"][0]["userId"]
    return call("POST", "/v2/users/human", {
        "username": login, "profile": {"givenName": given, "familyName": family},
        "email": {"email": login, "isVerified": True},
        "password": {"password": PASSWORD, "changeRequired": False}})["userId"]


def set_force_mfa(on):
    policy = call("GET", "/admin/v1/policies/login")["policy"]
    was = bool(policy.get("forceMfa"))
    keep = ["allowUsernamePassword", "allowRegister", "allowExternalIdp", "passwordlessType",
            "hidePasswordReset", "ignoreUnknownUsernames", "defaultRedirectUri",
            "passwordCheckLifetime", "externalLoginCheckLifetime", "mfaInitSkipLifetime",
            "secondFactorCheckLifetime", "multiFactorCheckLifetime", "allowDomainDiscovery",
            "disableLoginWithEmail", "disableLoginWithPhone", "forceMfaLocalOnly"]
    if was != on:
        body = {k: policy[k] for k in keep if k in policy}
        body["forceMfa"] = on
        call("PUT", "/admin/v1/policies/login", body)
    return was, policy.get("passwordlessType")


CREATE = """async (opts) => {
  const d = s => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4)), c => c.charCodeAt(0));
  const e = b => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\\+/g, '-').replace(/\\//g, '_').replace(/=+$/, '');
  const pk = opts.publicKey;
  pk.challenge = d(pk.challenge);
  pk.user.id = d(pk.user.id);
  (pk.excludeCredentials || []).forEach(c => c.id = d(c.id));
  const c = await navigator.credentials.create({publicKey: pk});
  return {id: c.id, rawId: e(c.rawId), type: c.type,
          response: {attestationObject: e(c.response.attestationObject), clientDataJSON: e(c.response.clientDataJSON)}};
}"""


def register_passkey(page, user_id):
    page.goto(LOGIN_UI)
    page.wait_for_load_state("networkidle")  # the login UI redirects first
    code = call("POST", f"/v2/users/{user_id}/passkeys/registration_link", {"returnCode": {}})["code"]
    reg = call("POST", f"/v2/users/{user_id}/passkeys", {"code": code, "domain": "localhost"})
    credential = page.evaluate(CREATE, reg["publicKeyCredentialCreationOptions"])
    call("POST", f"/v2/users/{user_id}/passkeys/{reg['passkeyId']}",
         {"publicKeyCredential": credential, "passkeyName": "Virtual key (passkey-check)"})


def sign_in(page, client_id, login, use_passkey):
    """Runs the sign-in and returns where it ended."""
    verifier = b64u(secrets.token_bytes(32))
    url = API + "/oauth/v2/authorize?" + urllib.parse.urlencode({
        "client_id": client_id, "redirect_uri": REDIRECT, "response_type": "code",
        "scope": "openid profile email", "prompt": "login", "state": "check",
        "code_challenge": b64u(hashlib.sha256(verifier.encode()).digest()),
        "code_challenge_method": "S256"})
    landed = {}

    def at_callback(route):
        landed["url"] = route.request.url
        route.fulfill(status=200, body="callback reached")

    page.route(WEB + "/**", at_callback)
    page.goto(url)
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
    query = urllib.parse.parse_qs(urllib.parse.urlparse(landed["url"]).query)
    body = urllib.parse.urlencode({
        "grant_type": "authorization_code", "code": query["code"][0], "redirect_uri": REDIRECT,
        "client_id": client_id, "code_verifier": verifier}).encode()
    with urllib.request.urlopen(urllib.request.Request(API + "/oauth/v2/token", data=body)) as r:
        tokens = json.load(r)
    access = claims(tokens["access_token"])
    return {"ended": "callback, with a code",
            "id_token_amr": claims(tokens["id_token"]).get("amr"),
            "access_token_amr": access.get("amr") if isinstance(access, dict) else access}


def main():
    client_id = web_client_id()
    force_mfa_was, passwordless = set_force_mfa(True)
    try:
        print(f"Force MFA on (was {'on' if force_mfa_was else 'off'}); passkeys: {passwordless}")
        with_key = user(WITH_KEY, "Passkey", "Check")
        user(WITHOUT_KEY, "Password", "Check")
        with sync_playwright() as p:
            browser = p.chromium.launch()
            ctx = browser.new_context()
            page = ctx.new_page()
            cdp = ctx.new_cdp_session(page)
            cdp.send("WebAuthn.enable")
            cdp.send("WebAuthn.addVirtualAuthenticator", {"options": {
                "protocol": "ctap2", "transport": "internal", "hasResidentKey": True,
                "hasUserVerification": True, "isUserVerified": True,
                "automaticPresenceSimulation": True}})
            register_passkey(page, with_key)
            results = {
                "passkey alone": sign_in(page, client_id, WITH_KEY, True),
                "password, user with a passkey": sign_in(
                    browser.new_context().new_page(), client_id, WITH_KEY, False),
                "password, user without a passkey": sign_in(
                    browser.new_context().new_page(), client_id, WITHOUT_KEY, False),
            }
            browser.close()
    finally:
        if not force_mfa_was:
            set_force_mfa(False)

    for name, r in results.items():
        print(f"{name}: {json.dumps(r)}")
    expected = (results["passkey alone"]["ended"].startswith("callback")
                and all(r["ended"] == "login page" and r["page"].endswith("/mfa/set")
                        for n, r in results.items() if n.startswith("password")))
    print("As decision 0004 records." if expected else "NOT as decision 0004 records: update it.")
    sys.exit(0 if expected else 1)


if __name__ == "__main__":
    main()
