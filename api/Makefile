# Local settings (identity provider, MFA) come from ../.env when it
# exists. Copy ../.env.example to ../.env; it is not committed.
-include ../.env

# Tools are pinned here and run with `go run`, so they stay out of go.mod.
# Dependabot does not see these versions; bump them by hand.
GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION := v1.9.0
SQLC_VERSION := v1.31.1
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
GOVULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)

# Defaults for the local database started by `make db-up` (see
# ../docker-compose.yml). The API connects as writ_app; migrations run as
# writ_owner. The host port is 54320, not 5432, so it does not collide with
# a PostgreSQL already installed on the machine.
POSTGRES_PORT ?= 54320
DATABASE_URL ?= postgres://writ_app:writ_app_dev@localhost:$(POSTGRES_PORT)/writ?sslmode=disable
MIGRATE_DATABASE_URL ?= postgres://writ_owner:writ_owner_dev@localhost:$(POSTGRES_PORT)/writ?sslmode=disable

# The identity provider. These defaults only let the API start locally:
# until they point at a real Zitadel instance, the probes work and every
# other endpoint answers 503. The audience is the Zitadel project ID or
# the application's client ID.
OIDC_ISSUER ?= http://localhost:8082
OIDC_AUDIENCE ?= writ-local

# local turns on the interactive API docs at /docs. The MFA variables are
# passed through when set; see docs/runbooks/zitadel-smoke-test.md.
ENVIRONMENT ?= local
export OIDC_REQUIRE_MFA OIDC_MFA_CLAIM OIDC_MFA_METHODS OIDC_JWKS_URL OIDC_INTROSPECTION_CLIENT_ID OIDC_INTROSPECTION_CLIENT_SECRET OIDC_INTROSPECTION_URL TENANT_SELF_SERVE REDIS_URL TRUSTED_PROXY_HOPS
# Free trials (decision 0064), as set in ../.env.
export TENANT_TRIALS
export MAIL_FROM MAIL_DIR PUBLIC_API_URL WEB_URL
# Facebook and Instagram (decisions 0024 and 0029): the stand-in
# (SOCIAL_DIR) or the real Meta app, as set in ../.env.
export SOCIAL_DIR SOCIAL_TOKEN_KEY META_APP_ID META_APP_SECRET META_VERIFY_TOKEN META_GRAPH_VERSION
# AI assistants (decision 0094): the stand-in (ASSIST_DIR) or Bedrock,
# as set in ../.env.
export ASSIST_DIR ASSIST_MODEL ASSIST_MONTHLY_TOKENS
# Webhooks (decision 0059), as set in ../.env.
export WEBHOOK_SECRET_KEY
# Own mailboxes (decision 0086): the same key for the API and the worker.
export MAILBOX_SECRET_KEY
# Writ's own sign-in pages (decision 0069), as make zitadel-seed prints them.
export SIGNIN_ZITADEL_TOKEN SIGNIN_STATE_KEY SIGNIN_CLIENT_KEY SIGNIN_PASSKEY_DOMAIN
# Paying for Writ (decision 0087): Helcim or the stand-in, as set in ../.env.
export BILLING_HELCIM_TOKEN BILLING_DIR BILLING_PLANS BILLING_WEBHOOK_VERIFIER
# Workspaces' payment links (decision 0088): Helcim or the stand-in, as set
# in ../.env.
export PAYMENTS_TOKEN_KEY PAYMENTS_DIR
# The web app's error reports (decision 0080), as set in ../.env.
export ERROR_REPORT_KEY
# The map's basemap (decision 0075): a PMTiles file in development, as set
# in ../.env (docs/runbooks/geodata.md).
export MAP_TILES_FILE MAP_TILES_BUCKET MAP_TILES_KEY MAP_TILES_REGION
# Import and export files (decision 0032): a folder in development, kept
# out of git (.gitignore). Deployed environments set FILES_BUCKET instead.
# The API, the worker and the purge tool need the same one.
FILES_DIR ?= $(abspath $(CURDIR)/../.files)
ifneq ($(strip $(FILES_BUCKET)),)
FILES_DIR :=
endif
export FILES_DIR FILES_BUCKET FILES_REGION
# Required by the API and the worker (decision 0021); there is no default.
# Generate one for ../.env with: openssl rand -base64 32
export ERASURE_KEY

.PHONY: run worker test lint vuln generate migrate migrate-status devtoken

run:
	DATABASE_URL="$(DATABASE_URL)" OIDC_ISSUER="$(OIDC_ISSUER)" OIDC_AUDIENCE="$(OIDC_AUDIENCE)" \
		ENVIRONMENT="$(ENVIRONMENT)" go run ./cmd/server

# Work background jobs (imports, exports, email) against the local
# database. With MAIL_FROM set, email is written to files in MAIL_DIR.
worker:
	DATABASE_URL="$(DATABASE_URL)" go run ./cmd/worker

# Sign in through the browser and print an access token. Needs OIDC_ISSUER
# and OIDC_DEVTOKEN_CLIENT_ID. Use as: TOKEN=$$(make -s devtoken)
# To see what is in the token instead: make devtoken ARGS=--claims
devtoken:
	@OIDC_ISSUER="$(OIDC_ISSUER)" OIDC_DEVTOKEN_CLIENT_ID="$(OIDC_DEVTOKEN_CLIENT_ID)" go run ./cmd/devtoken $(ARGS)

# The database tests start PostgreSQL in Docker. `go test -short ./...`
# skips them.
test:
	go test -race ./...

lint:
	$(GOLANGCI_LINT) run ./...

vuln:
	$(GOVULNCHECK) ./...

# Regenerate Go code from ../openapi/openapi.yaml and from the SQL queries.
# Use `make generate` at the repo root to regenerate the web client as well.
generate:
	go generate ./...
	$(SQLC) generate

# Apply migrations to the local database: Writ's, then River's. Never
# point this at production.
migrate:
	DATABASE_URL="$(MIGRATE_DATABASE_URL)" go run ./cmd/migrate up

migrate-status:
	DATABASE_URL="$(MIGRATE_DATABASE_URL)" go run ./cmd/migrate status
