"""Helpers shared by the checks against the local Zitadel (passkey-check.py,
session-check.py). Local and fictional only: they refuse any Zitadel but
http://localhost. See docs/runbooks/zitadel-local.md.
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

API = os.environ.get("ZITADEL_URL", "http://localhost:8180")
LOGIN_UI = os.environ.get("ZITADEL_LOGIN_URL", "http://localhost:8181/ui/v2/login/")
WEB = os.environ.get("APP_URL", "http://localhost:3000")
REDIRECT = WEB + "/api/auth/callback"
PASSWORD = "Passkey-check-1!"

if not API.startswith("http://localhost"):
    sys.exit("These checks run against the local Zitadel only.")


def token(name):
    """A token the first setup wrote to the compose volume: seed.pat (an
    administrator) or login-client.pat (the login UI's, IAM_LOGIN_CLIENT)."""
    return subprocess.run(
        ["docker", "compose", "--profile", "zitadel", "exec", "-T", "zitadel-login",
         "cat", "/zitadel/bootstrap/" + name],
        check=True, capture_output=True, text=True).stdout.strip()


class Client:
    def __init__(self, pat):
        self.pat = pat

    def call(self, method, path, body=None, fail=True):
        """Calls Zitadel's API. With fail=False an error is returned as
        {"error": status, ...body} instead of ending the run."""
        data = None if method == "GET" else json.dumps(body or {}).encode()
        req = urllib.request.Request(API + path, method=method, data=data, headers={
            "Authorization": "Bearer " + self.pat, "Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req) as r:
                return json.load(r)
        except urllib.error.HTTPError as e:
            text = e.read().decode()
            if fail:
                sys.exit(f"{method} {path}: {e.code} {text}")
            try:
                return {"error": e.code, **json.loads(text)}
            except ValueError:
                return {"error": e.code, "message": text}


def b64u(b):
    return base64.urlsafe_b64encode(b).rstrip(b"=").decode()


def claims(jwt):
    if jwt.count(".") != 2:
        return "opaque"
    part = jwt.split(".")[1]
    return json.loads(base64.urlsafe_b64decode(part + "=" * (-len(part) % 4)))


def web_client_id(admin):
    projects = admin.call("POST", "/management/v1/projects/_search", {"queries": [
        {"nameQuery": {"name": "Writ", "method": "TEXT_QUERY_METHOD_EQUALS"}}]})
    if not projects.get("result"):
        sys.exit("No project Writ: run make zitadel-seed first.")
    apps = admin.call("POST", f"/management/v1/projects/{projects['result'][0]['id']}/apps/_search")
    for a in apps.get("result", []):
        if a["name"] == "Writ web (local)":
            return a["oidcConfig"]["clientId"]
    sys.exit("No application 'Writ web (local)': run make zitadel-seed first.")


def user(admin, login, given, family):
    """The fictional user with this login name, made if missing."""
    found = admin.call("POST", "/v2/users", {"queries": [
        {"userNameQuery": {"userName": login, "method": "TEXT_QUERY_METHOD_EQUALS"}}]})
    if found.get("result"):
        return found["result"][0]["userId"]
    user_id = admin.call("POST", "/v2/users/human", {
        "username": login, "profile": {"givenName": given, "familyName": family},
        "email": {"email": login, "isVerified": True},
        "password": {"password": PASSWORD, "changeRequired": False}})["userId"]
    # Zitadel finds users by login name through a projection, which may lag
    # the creation on a fresh instance: a session asked for at once can be
    # told the user does not exist. Wait until it is found (ten seconds).
    import time
    by_login = {"queries": [{"loginNameQuery": {"loginName": login}}]}
    for _ in range(40):
        if admin.call("POST", "/v2/users", by_login).get("result"):
            break
        time.sleep(0.25)
    return user_id


LOGIN_POLICY_FIELDS = [
    "allowUsernamePassword", "allowRegister", "allowExternalIdp", "forceMfa", "passwordlessType",
    "hidePasswordReset", "ignoreUnknownUsernames", "defaultRedirectUri", "passwordCheckLifetime",
    "externalLoginCheckLifetime", "mfaInitSkipLifetime", "secondFactorCheckLifetime",
    "multiFactorCheckLifetime", "allowDomainDiscovery", "disableLoginWithEmail",
    "disableLoginWithPhone", "forceMfaLocalOnly"]


def login_policy(admin, **changes):
    """Sets fields of the instance's login policy and returns the values
    they had, to put back with login_policy(admin, **returned)."""
    policy = admin.call("GET", "/admin/v1/policies/login")["policy"]
    before = {k: policy.get(k, False) for k in changes}
    if any(bool(policy.get(k)) != bool(v) for k, v in changes.items()):
        body = {k: policy[k] for k in LOGIN_POLICY_FIELDS if k in policy}
        body.update(changes)
        admin.call("PUT", "/admin/v1/policies/login", body)
    return before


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

GET = """async (opts) => {
  const d = s => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4)), c => c.charCodeAt(0));
  const e = b => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\\+/g, '-').replace(/\\//g, '_').replace(/=+$/, '');
  const pk = opts.publicKey;
  pk.challenge = d(pk.challenge);
  (pk.allowCredentials || []).forEach(c => c.id = d(c.id));
  const c = await navigator.credentials.get({publicKey: pk});
  return {id: c.id, rawId: e(c.rawId), type: c.type,
          response: {authenticatorData: e(c.response.authenticatorData), clientDataJSON: e(c.response.clientDataJSON),
                     signature: e(c.response.signature), userHandle: c.response.userHandle ? e(c.response.userHandle) : null}};
}"""


def virtual_authenticator(context, page, usb=False):
    """Gives the page a platform authenticator that verifies the user, or
    a security key."""
    cdp = context.new_cdp_session(page)
    cdp.send("WebAuthn.enable")
    cdp.send("WebAuthn.addVirtualAuthenticator", {"options": {
        "protocol": "ctap2", "transport": "usb" if usb else "internal", "hasResidentKey": True,
        "hasUserVerification": True, "isUserVerified": True,
        "automaticPresenceSimulation": True}})


def register_passkey(admin, page, user_id, domain="localhost"):
    """Registers a passkey for the user from the page's authenticator. The
    page must be on an origin whose host is the domain."""
    code = admin.call("POST", f"/v2/users/{user_id}/passkeys/registration_link", {"returnCode": {}})["code"]
    reg = admin.call("POST", f"/v2/users/{user_id}/passkeys", {"code": code, "domain": domain})
    credential = page.evaluate(CREATE, reg["publicKeyCredentialCreationOptions"])
    admin.call("POST", f"/v2/users/{user_id}/passkeys/{reg['passkeyId']}",
               {"publicKeyCredential": credential, "passkeyName": "Virtual key (local check)"})


def totp(secret, at=None):
    """The current six-digit code for a base32 TOTP secret (RFC 6238)."""
    import hmac
    import struct
    import time
    key = base64.b32decode(secret.upper() + "=" * (-len(secret) % 8))
    counter = int((at or time.time()) // 30)
    digest = hmac.new(key, struct.pack(">Q", counter), hashlib.sha1).digest()
    offset = digest[-1] & 0x0F
    return f"{(struct.unpack('>I', digest[offset:offset + 4])[0] & 0x7FFFFFFF) % 1000000:06d}"


class Authorization:
    """The web app's sign-in (authorization code with PKCE), started without a
    browser: Zitadel's redirect names the auth request a login UI finishes."""

    def __init__(self, client_id):
        self.client_id = client_id
        self.verifier = b64u(secrets.token_bytes(32))
        self.url = API + "/oauth/v2/authorize?" + urllib.parse.urlencode({
            "client_id": client_id, "redirect_uri": REDIRECT, "response_type": "code",
            "scope": "openid profile email", "prompt": "login", "state": "check",
            "code_challenge": b64u(hashlib.sha256(self.verifier.encode()).digest()),
            "code_challenge_method": "S256"})

    def auth_request(self):
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, *args, **kwargs):
                return None
        try:
            urllib.request.build_opener(NoRedirect).open(self.url)
        except urllib.error.HTTPError as e:
            location = e.headers["Location"]
            return urllib.parse.parse_qs(urllib.parse.urlparse(location).query)["authRequest"][0]
        sys.exit("Zitadel did not redirect to a login UI.")

    def tokens(self, callback_url):
        """Exchanges the code in the callback URL for tokens."""
        query = urllib.parse.parse_qs(urllib.parse.urlparse(callback_url).query)
        body = urllib.parse.urlencode({
            "grant_type": "authorization_code", "code": query["code"][0], "redirect_uri": REDIRECT,
            "client_id": self.client_id, "code_verifier": self.verifier}).encode()
        with urllib.request.urlopen(urllib.request.Request(API + "/oauth/v2/token", data=body)) as r:
            return json.load(r)
