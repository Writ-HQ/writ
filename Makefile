# Run from the repo root.
GENERATED := api/internal/oapi web/src/lib/api \
	api/internal/tenants/tenantsdb api/internal/auth/authdb api/internal/audit/auditdb \
	api/internal/contacts/contactsdb api/internal/cases/casesdb api/internal/imports/importsdb \
	api/internal/exports/exportsdb api/internal/messaging/messagingdb \
	api/internal/forms/formsdb api/internal/social/socialdb

.PHONY: run web worker test lint vuln migrate migrate-status devtoken db-up db-down redis-up demo-seed \
	zitadel-up zitadel-seed zitadel-down generate generate-api generate-web generate-check infra-check \
	staging-off staging-on staging-status

# Every Terraform directory: the two that are applied and the modules.
INFRA_DIRS := infra/bootstrap infra/environments/staging infra/environments/production \
	infra/modules/network infra/modules/database infra/modules/ecs-service \
	infra/modules/github-deploy infra/modules/environment

run worker test lint vuln migrate migrate-status:
	$(MAKE) -C api $@

# The web app as it runs once deployed: built first, so pages open at full
# speed (`next dev` compiles each one the first time it is opened). Changes
# to the code need it run again.
web: web/node_modules/.package-lock.json
	npm --prefix web run build
	npm --prefix web run start

devtoken:
	@$(MAKE) -s -C api $@ ARGS="$(ARGS)"

# Start the local PostgreSQL and wait until it accepts connections.
db-up:
	docker compose up -d --wait postgres

# Start local Redis, for rate limiting. Then set
# REDIS_URL=redis://localhost:63790/0 in .env.
redis-up:
	docker compose up -d --wait redis

# Stop it. The data volume is kept; `docker compose down -v` removes it.
db-down:
	docker compose down

# A local Zitadel with Login V2 and its own Postgres (decision 0033;
# docs/runbooks/zitadel-local.md): http://localhost:8180, sign-in pages at
# http://localhost:8181/ui/v2/login. Then `make zitadel-seed` once.
zitadel-up:
	docker compose --profile zitadel up -d --wait zitadel-db zitadel zitadel-login

# Creates the Writ project and its two applications in the local Zitadel
# and prints the settings for .env and web/.env.local.
zitadel-seed:
	./infra/zitadel/local/seed.sh

# Fills the local Writ with a demo: a login, a team and two workspaces of
# made-up data (docs/runbooks/demo.md). Needs the whole local stack running.
demo-seed:
	cd infra/zitadel/local && python3 demo.py

# Stops it. Its data is kept; after `docker compose --profile zitadel rm
# -f zitadel-login zitadel zitadel-db`, `docker volume rm
# writ_zitadel-db-data writ_zitadel-bootstrap` removes it, and every local
# account with it.
zitadel-down:
	docker compose --profile zitadel stop zitadel-login zitadel zitadel-db

# Regenerate all code derived from openapi/openapi.yaml and the SQL queries.
generate: generate-api generate-web

generate-api:
	$(MAKE) -C api generate

generate-web: web/node_modules/.package-lock.json
	npm --prefix web run generate:api

web/node_modules/.package-lock.json: web/package-lock.json
	npm --prefix web ci

# Fail if the committed generated code differs from what the spec and the
# SQL queries produce.
generate-check: generate
	@if [ -n "$$(git status --porcelain -- $(GENERATED))" ]; then \
		echo "Generated code is out of date. Run 'make generate' and commit the result:"; \
		git status --short -- $(GENERATED); \
		git --no-pager diff -- $(GENERATED); \
		exit 1; \
	fi
	@echo "Generated code is up to date."

# Format check, validation and plan tests for the Terraform code. Needs no
# AWS credentials and never touches AWS: the tests plan against a mocked
# provider. This is not `terraform plan` and never applies anything.
infra-check:
	terraform fmt -check -recursive infra
	@set -e; for dir in $(INFRA_DIRS); do \
		echo "== $$dir"; \
		terraform -chdir=$$dir init -backend=false -input=false >/dev/null; \
		terraform -chdir=$$dir validate; \
		if [ -d $$dir/tests ]; then terraform -chdir=$$dir test; fi; \
	done
	bash infra/scripts/staging-power.test.sh
	bash .github/scripts/release-commit.test.sh
	bash .github/scripts/deploy-changes.test.sh
	bash .github/scripts/release-notes.test.sh

# Turn all of staging off or on with one command, or see what is on
# (decision 0084). Uses AWS_PROFILE and AWS_REGION; acts on real AWS.
staging-off:
	infra/scripts/staging-power.sh off

staging-on:
	infra/scripts/staging-power.sh on

staging-status:
	infra/scripts/staging-power.sh status
