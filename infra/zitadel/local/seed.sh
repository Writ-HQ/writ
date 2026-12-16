#!/bin/sh
# Creates, in the local Zitadel (`make zitadel-up`), what Writ needs to
# sign people in, and prints the settings for .env and web/.env.local
# (docs/runbooks/zitadel-local.md):
#
#   * the project "Writ", whose ID is the API's OIDC_AUDIENCE;
#   * "Writ web (local)": a web application, PKCE, development mode,
#     JWT access tokens, for the web app at http://localhost:3000;
#   * "Writ devtoken (local)": a native application with the device code
#     grant and JWT access tokens, for `make devtoken`.
#
# It runs as the "seed" machine user the first setup made, whose token is
# on the compose volume. Run it again at will: what exists is kept.
# Fictional, local data only. Needs curl and jq.
set -eu

API=${ZITADEL_URL:-http://localhost:8180}
WEB=${APP_URL:-http://localhost:3000}

command -v jq >/dev/null || {
	echo "seed.sh needs jq." >&2
	exit 1
}

# The login container has the volume and a shell; Zitadel's image has
# neither shell nor cat.
PAT=$(docker compose --profile zitadel exec -T zitadel-login cat /zitadel/bootstrap/seed.pat)

call() {
	body=${3-}
	[ -n "$body" ] || body='{}'
	curl -fsS -X "$1" "$API$2" \
		-H "Authorization: Bearer $PAT" \
		-H "Content-Type: application/json" \
		--data "$body"
}

project=$(call POST /management/v1/projects/_search \
	'{"queries":[{"nameQuery":{"name":"Writ","method":"TEXT_QUERY_METHOD_EQUALS"}}]}' |
	jq -r '.result[0].id // empty')
if [ -z "$project" ]; then
	project=$(call POST /management/v1/projects '{"name":"Writ"}' | jq -r .id)
fi

# The client ID of the project's application with this name, made by the
# given body if there is none.
app() {
	id=$(call POST "/management/v1/projects/$project/apps/_search" '{}' |
		jq -r --arg name "$1" '.result[]? | select(.name == $name) | .oidcConfig.clientId')
	if [ -z "$id" ]; then
		id=$(call POST "/management/v1/projects/$project/apps/oidc" "$2" | jq -r .clientId)
	fi
	echo "$id"
}

web=$(app "Writ web (local)" "$(jq -n --arg web "$WEB" '{
	name: "Writ web (local)",
	appType: "OIDC_APP_TYPE_WEB",
	authMethodType: "OIDC_AUTH_METHOD_TYPE_NONE",
	responseTypes: ["OIDC_RESPONSE_TYPE_CODE"],
	grantTypes: ["OIDC_GRANT_TYPE_AUTHORIZATION_CODE", "OIDC_GRANT_TYPE_REFRESH_TOKEN"],
	redirectUris: [($web + "/api/auth/callback")],
	postLogoutRedirectUris: [($web + "/en"), ($web + "/fr")],
	accessTokenType: "OIDC_TOKEN_TYPE_JWT",
	devMode: true
}')")

devtoken=$(app "Writ devtoken (local)" '{
	"name": "Writ devtoken (local)",
	"appType": "OIDC_APP_TYPE_NATIVE",
	"authMethodType": "OIDC_AUTH_METHOD_TYPE_NONE",
	"responseTypes": ["OIDC_RESPONSE_TYPE_CODE"],
	"grantTypes": ["OIDC_GRANT_TYPE_DEVICE_CODE"],
	"redirectUris": [],
	"accessTokenType": "OIDC_TOKEN_TYPE_JWT",
	"devMode": true
}')

# The API asks Zitadel about each access token (introspection, decision
# 0069) as an API application of the project. Zitadel shows a secret only
# once, so a run that finds the application makes it a new one.
introspection=$(call POST "/management/v1/projects/$project/apps/_search" '{}' |
	jq -r '.result[]? | select(.name == "Writ API (local)") | .id')
if [ -z "$introspection" ]; then
	made=$(call POST "/management/v1/projects/$project/apps/api" \
		'{"name": "Writ API (local)", "authMethodType": "API_AUTH_METHOD_TYPE_BASIC"}')
	introspection_id=$(echo "$made" | jq -r .clientId)
	introspection_secret=$(echo "$made" | jq -r .clientSecret)
else
	introspection_id=$(call POST "/management/v1/projects/$project/apps/_search" '{}' |
		jq -r '.result[]? | select(.name == "Writ API (local)") | .apiConfig.clientId')
	introspection_secret=$(call POST "/management/v1/projects/$project/apps/$introspection/api_config/_generate_client_secret" '{}' |
		jq -r .clientSecret)
fi

# Writ's own sign-in pages (decision 0069): the API calls Zitadel's
# Session API as the login client. Locally that is the login container's
# own token; a deployed environment has a machine user of its own
# (docs/runbooks/zitadel.md). The two keys are made afresh on each run.
login_pat=$(docker compose --profile zitadel exec -T zitadel-login cat /zitadel/bootstrap/login-client.pat)
state_key=$(openssl rand -base64 32)
client_key=$(openssl rand -base64 32)

cat <<EOF
The local Zitadel is ready. Sign in as admin@example.ca (password in
docker-compose.yml, ZITADEL_ADMIN_PASSWORD) at $API/ui/console.

In .env (the API and make devtoken):
OIDC_ISSUER=$API
OIDC_AUDIENCE=$project
OIDC_DEVTOKEN_CLIENT_ID=$devtoken
OIDC_INTROSPECTION_CLIENT_ID=$introspection_id
OIDC_INTROSPECTION_CLIENT_SECRET=$introspection_secret
SIGNIN_ZITADEL_TOKEN=$login_pat
SIGNIN_STATE_KEY=$state_key
SIGNIN_CLIENT_KEY=$client_key
WEB_URL=$WEB

In web/.env.local:
OIDC_ISSUER=$API
OIDC_CLIENT_ID=$web
SIGNIN_REQUIRE_MFA=false   # this Zitadel does not force a second factor
SIGNIN_CLIENT_KEY=$client_key   # the same as the API's
EOF
