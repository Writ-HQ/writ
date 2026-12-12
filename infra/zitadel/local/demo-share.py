#!/usr/bin/env python3
"""Shares the local demo (demo.py) through an ngrok tunnel, so someone
elsewhere can sign in and click through the whole app from a link while
this laptop runs it (docs/runbooks/demo.md, "Sharing it").

With the local stack running as for the demo (database, Zitadel, the
worker) and `make demo-seed` done, run from the repository root:

    python3 infra/zitadel/local/demo-share.py

and keep it running; Ctrl-C stops everything it started. It:

  1. opens an ngrok tunnel to a small proxy on port 8095 (DEMO_DOMAIN names
     the account's static domain, if it has one; otherwise ngrok gives a
     new address each time);
  2. runs that proxy (Caddy, in Docker), which sends Zitadel's OpenID
     endpoints and its v2 API to the local Zitadel, /v1 to a second copy of
     the API on port 8081, and everything else to a second web app on port
     3002. Zitadel's console and login pages are not reachable through it:
     the local administrator's password is in the repository;
  3. tells Zitadel the tunnel's address is its own (a trusted domain, with
     the x-zitadel-instance-host and x-zitadel-public-host headers), and
     makes a web application "Writ web (demo)" whose sign-ins go to the
     tunnel's /login;
  4. gives the demo owner an authenticator app (TOTP), since a web app that
     is not on localhost requires a second step, and turns on Force MFA
     while it runs (Writ's sign-in asks for the second step only then),
     putting the setting back when it stops. The secret is kept in
     .env.demo (ignored by git) so the same authenticator entry keeps
     working;
  5. starts the API copy and the web app copy with the tunnel's address in
     OIDC_ISSUER, WEB_URL, APP_URL and so on, leaving the usual ones on
     8080 and 3000 as they are.

Local and fictional data only. The tunnel is public: anyone with the link
and the demo login can sign in while it runs.
"""
import json
import os
import pathlib
import signal
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

from zitadel_local import Client, login_policy, token, totp

ROOT = pathlib.Path(__file__).resolve().parents[3]
PROXY_PORT, API_PORT, WEB_PORT = 8095, 8081, 3002
DEMO_USER = "demo@example.ca"
DEMO_APP = "Writ web (demo)"
SECRET_FILE = ROOT / ".env.demo"
PROXY_NAME = "writ-demo-proxy"

CADDYFILE = """\
:{proxy} {{
	@zitadel path /.well-known/openid-configuration /oauth/* /oidc/* /v2/*
	handle @zitadel {{
		reverse_proxy host.docker.internal:8180 {{
			header_up x-zitadel-instance-host localhost
			header_up x-zitadel-public-host {{host}}
			header_up X-Forwarded-Proto https
		}}
	}}
	handle /v1/* {{
		reverse_proxy host.docker.internal:{api} {{
			header_up X-Forwarded-Proto https
		}}
	}}
	handle {{
		reverse_proxy host.docker.internal:{web} {{
			header_up X-Forwarded-Proto https
		}}
	}}
}}
"""

children = []


def dotenv(path):
    """KEY=VALUE lines of an env file, without comments or quotes."""
    values = {}
    for line in pathlib.Path(path).read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        values[key.strip()] = value.split(" #")[0].strip().strip('"').strip("'")
    return values


def wait_for(url, what, seconds=180):
    end = time.time() + seconds
    while time.time() < end:
        try:
            with urllib.request.urlopen(url, timeout=5):
                return
        except urllib.error.HTTPError:
            return  # it answers
        except Exception:
            time.sleep(2)
    stop(f"{what} did not start: see its log.")


# What stop() puts back: the login policy's Force MFA as it was.
restore = {}


def stop(message=None):
    if restore:
        login_policy(restore["admin"], **restore["policy"])
    for p in children:
        if p.poll() is None:
            p.terminate()
    for p in children:
        try:
            p.wait(timeout=10)
        except subprocess.TimeoutExpired:
            p.kill()
    subprocess.run(["docker", "rm", "-f", PROXY_NAME], capture_output=True)
    sys.exit(message)


def tunnel():
    """Starts ngrok and returns its public https address."""
    command = ["ngrok", "http", str(PROXY_PORT), "--log", "stdout", "--log-format", "json"]
    if os.environ.get("DEMO_DOMAIN"):
        command += ["--url", os.environ["DEMO_DOMAIN"]]
    p = subprocess.Popen(command, stdout=subprocess.PIPE, text=True)
    children.append(p)
    for line in p.stdout:
        try:
            event = json.loads(line)
        except ValueError:
            continue
        if event.get("url", "").startswith("https://"):
            return event["url"].rstrip("/")
        if event.get("lvl") in ("eror", "crit"):
            stop("ngrok: " + str(event.get("err") or event.get("msg")))
    stop("ngrok stopped before giving an address.")


def proxy():
    folder = pathlib.Path(tempfile.mkdtemp(prefix="writ-demo-"))
    (folder / "Caddyfile").write_text(CADDYFILE.format(proxy=PROXY_PORT, api=API_PORT, web=WEB_PORT))
    subprocess.run(["docker", "rm", "-f", PROXY_NAME], capture_output=True)
    subprocess.run(["docker", "run", "-d", "--rm", "--name", PROXY_NAME,
                    "--add-host", "host.docker.internal:host-gateway",
                    "-p", f"127.0.0.1:{PROXY_PORT}:{PROXY_PORT}",
                    "-v", f"{folder / 'Caddyfile'}:/etc/caddy/Caddyfile:ro", "caddy:2"],
                   check=True, capture_output=True)


def zitadel(admin, public):
    host = public.removeprefix("https://")
    admin.call("POST", "/admin/v1/trusted_domains", {"domain": host}, fail=False)

    project = admin.call("POST", "/management/v1/projects/_search", {"queries": [
        {"nameQuery": {"name": "Writ", "method": "TEXT_QUERY_METHOD_EQUALS"}}]})["result"][0]["id"]
    apps = admin.call("POST", f"/management/v1/projects/{project}/apps/_search", {}).get("result", [])
    app = next((a for a in apps if a["name"] == DEMO_APP), None)
    config = {
        "redirectUris": [public + "/api/auth/callback"],
        "responseTypes": ["OIDC_RESPONSE_TYPE_CODE"],
        "grantTypes": ["OIDC_GRANT_TYPE_AUTHORIZATION_CODE", "OIDC_GRANT_TYPE_REFRESH_TOKEN"],
        "appType": "OIDC_APP_TYPE_WEB",
        "authMethodType": "OIDC_AUTH_METHOD_TYPE_NONE",
        "postLogoutRedirectUris": [public + "/en", public + "/fr"],
        "accessTokenType": "OIDC_TOKEN_TYPE_JWT",
        "devMode": True,
    }
    if app is None:
        app_id = admin.call("POST", f"/management/v1/projects/{project}/apps/oidc",
                            {"name": DEMO_APP, **config})["appId"]
    else:
        app_id = app["id"]
    config["loginVersion"] = {"loginV2": {"baseUri": public}}
    answer = admin.call("PUT", f"/management/v1/projects/{project}/apps/{app_id}/oidc_config", config, fail=False)
    if "details" not in answer and "No changes" not in str(answer.get("message")):
        stop(f"{DEMO_APP}: {answer.get('message')}")
    client_id = admin.call("GET", f"/management/v1/projects/{project}/apps/{app_id}")["app"]["oidcConfig"]["clientId"]
    return client_id


def authenticator(admin):
    """The demo owner's TOTP secret, enrolled if missing."""
    found = admin.call("POST", "/v2/users", {"queries": [
        {"userNameQuery": {"userName": DEMO_USER, "method": "TEXT_QUERY_METHOD_EQUALS"}}]})
    if not found.get("result"):
        stop("No demo user: run make demo-seed first.")
    uid = found["result"][0]["userId"]
    methods = admin.call("GET", f"/v2/users/{uid}/authentication_methods").get("authMethodTypes", [])
    saved = dotenv(SECRET_FILE).get("DEMO_TOTP_SECRET") if SECRET_FILE.exists() else None
    if saved and "AUTHENTICATION_METHOD_TYPE_TOTP" in methods:
        return saved
    admin.call("DELETE", f"/v2/users/{uid}/totp", fail=False)
    secret = admin.call("POST", f"/v2/users/{uid}/totp")["secret"]
    admin.call("POST", f"/v2/users/{uid}/totp/verify", {"code": totp(secret)})
    SECRET_FILE.write_text(
        "# The demo owner's authenticator app secret (infra/zitadel/local/demo-share.py).\n"
        "# Local, fictional account only.\n"
        f"DEMO_TOTP_SECRET={secret}\n")
    return secret


def main():
    signal.signal(signal.SIGTERM, lambda *_: stop())
    admin = Client(token("seed.pat"))
    print("Starting the tunnel...")
    public = tunnel()
    proxy()
    client_id = zitadel(admin, public)
    secret = authenticator(admin)
    restore.update(admin=admin, policy=login_policy(admin, forceMfa=True))

    logs = pathlib.Path(tempfile.mkdtemp(prefix="writ-demo-logs-"))
    # api/Makefile reads .env as make variables, which only the command line overrides.
    children.append(subprocess.Popen(
        ["make", "run", f"OIDC_ISSUER={public}", f"WEB_URL={public}", f"PUBLIC_API_URL={public}"],
        cwd=ROOT / "api", env={**os.environ, "PORT": str(API_PORT)},
        stdout=open(logs / "api.log", "w"), stderr=subprocess.STDOUT))
    web_env = {**os.environ, "PORT": str(WEB_PORT), "APP_URL": public, "OIDC_ISSUER": public,
               "OIDC_CLIENT_ID": client_id, "API_URL": f"http://localhost:{API_PORT}",
               "NEXT_PUBLIC_API_URL": public, "SIGNIN_REQUIRE_MFA": "true",
               "DEMO_HOST": public.removeprefix("https://")}
    children.append(subprocess.Popen(["npx", "next", "dev", "-p", str(WEB_PORT)], cwd=ROOT / "web", env=web_env,
                                     stdout=open(logs / "web.log", "w"), stderr=subprocess.STDOUT))
    print(f"Starting the API and the web app (logs in {logs})...")
    wait_for(f"http://localhost:{API_PORT}/healthz", "The API")
    wait_for(f"http://localhost:{WEB_PORT}/en/login", "The web app")

    print(f"""
The demo is shared. Keep this running; Ctrl-C stops it.

  Link:      {public}/en/login
  Email:     {DEMO_USER}
  Password:  Writ-Demo-2026!
  Code:      from an authenticator app with this key (Writ demo):
             {secret}
             otpauth://totp/Writ%20demo:{DEMO_USER}?secret={secret}&issuer=Writ%20demo
""")
    while all(p.poll() is None for p in children):
        time.sleep(2)
    stop(f"Something it started has stopped: see the logs in {logs}.")


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        stop()
