#!/usr/bin/env python3
"""Sends the local web app's sign-ins to Writ's own pages, or back to
Zitadel's (decision 0069).

    python3 infra/zitadel/local/own-sign-in.py on
    python3 infra/zitadel/local/own-sign-in.py off

Zitadel ignores each application's login setting while the instance
feature "Login V2 required" is on (internal/query/oidc_client.go: the
instance's base URI wins). So `on`:

  1. turns "Login V2 required" off for the instance;
  2. sets the "Writ web (local)" application's login UI to the web app
     (APP_URL, default http://localhost:3000): Zitadel then sends its
     sign-ins to /login?authRequest=...;
  3. sets every other application with no login setting (the console,
     the devtoken app) to Zitadel's own Login V2, so they keep it rather
     than falling back to the legacy login.

`off` turns "Login V2 required" back on, which sends every application to
Zitadel's Login V2 again whatever it says.

Needs the API running with the SIGNIN_* lines `make zitadel-seed` printed,
and the web app with SIGNIN_CLIENT_KEY. Local only. Standard library only.
"""
import os
import sys

from zitadel_local import Client, token

WEB_APP = "Writ web (local)"
APP_URL = os.environ.get("APP_URL", "http://localhost:3000")
ZITADEL_LOGIN = "http://localhost:8181/ui/v2/login"

# The fields of an OIDC configuration that PUT .../oidc_config takes back.
READ_ONLY = {"clientId", "noneCompliant", "complianceProblems", "allowedOrigins", "skipNativeAppSuccessPage"}


def apps(admin):
    """Every OIDC application of every project: (project id, app)."""
    for project in admin.call("POST", "/management/v1/projects/_search", {})["result"]:
        for app in admin.call("POST", f"/management/v1/projects/{project['id']}/apps/_search", {}).get("result", []):
            if "oidcConfig" in app:
                yield project["id"], app


def set_login(admin, project_id, app, base_uri):
    config = {k: v for k, v in app["oidcConfig"].items() if k not in READ_ONLY}
    config["loginVersion"] = {"loginV2": {"baseUri": base_uri}}
    answer = admin.call("PUT", f"/management/v1/projects/{project_id}/apps/{app['id']}/oidc_config", config, fail=False)
    if "details" not in answer and "No changes" not in str(answer.get("message")):
        sys.exit(f"{app['name']}: {answer.get('message')}")


def main():
    if len(sys.argv) != 2 or sys.argv[1] not in ("on", "off"):
        sys.exit(__doc__)
    if not APP_URL.startswith(("http://localhost", "http://127.0.0.1")):
        sys.exit("own-sign-in.py runs against a local web app only.")
    admin = Client(token("seed.pat"))
    if sys.argv[1] == "off":
        admin.call("PUT", "/v2/features/instance", {"loginV2": {"required": True, "baseUri": ZITADEL_LOGIN + "/"}})
        print("Every application signs in through Zitadel's Login V2 again.")
        return
    admin.call("PUT", "/v2/features/instance", {"loginV2": {"required": False, "baseUri": ZITADEL_LOGIN + "/"}})
    found = False
    for project_id, app in apps(admin):
        if app["name"] == WEB_APP:
            set_login(admin, project_id, app, APP_URL)
            found = True
        elif not app["oidcConfig"].get("loginVersion"):
            set_login(admin, project_id, app, ZITADEL_LOGIN)
            print(f"{app['name']}: Zitadel's Login V2")
    if not found:
        sys.exit(f"No application named {WEB_APP!r}: run make zitadel-seed first.")
    print(f"{WEB_APP}: Writ's own sign-in at {APP_URL}/login")


if __name__ == "__main__":
    main()
