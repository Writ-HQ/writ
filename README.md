<p align="center"><img src="docs/readme/banner.svg" alt="Writ: the bilingual CRM for organisations in Canada" width="100%"></p>

> **Private and confidential.** Writ is proprietary software, not open source. All rights reserved. Nothing here may be copied, shared or reused outside the team.

Writ is a CRM that many organisations use at once: constituency offices, political campaigns, advocacy groups, charities and businesses in Canada. It keeps their contacts, casework, email, social inbox, petitions, memberships and volunteers in one place, in English and French.

Each customer is a **tenant**. Tenants are often political opponents or competitors, so **keeping their data apart is the most important thing the system does.**

**New here?** Read this page, [run Writ locally](#run-it-locally), then read [CLAUDE.md](CLAUDE.md): it holds the project's rules, and they apply to people as much as to Claude.

- [Where things stand](#where-things-stand)
- [Technology](#technology)
- [Architecture](#architecture)
- [How tenants are kept apart](#how-tenants-are-kept-apart)
- [What is where](#what-is-where)
- [Run it locally](#run-it-locally)
- [Making a change](#making-a-change)
- [Infrastructure and deploys](#infrastructure-and-deploys)
- [Where to read more](#where-to-read-more)

## Where things stand

Writ is being prepared for its first pilot, with a constituency office.

| Area | Status |
|---|---|
| API, worker and web app | Built, with automated tests |
| AWS staging | Written in Terraform and tested against a mock; **not applied yet** |
| Automatic deploys | Written; off until staging exists |
| Email (Amazon SES), Facebook and Instagram, Stripe | Built; not yet run against the real services |
| Production | Does not exist yet |

What has to happen before the pilot and the launch is in [docs/before-launch.md](docs/before-launch.md).

## Technology

<p align="center"><img src="docs/readme/stack.svg" alt="Web: Next.js, React, TypeScript, Tailwind CSS. API and data: Go, PostgreSQL, Redis or Valkey, OpenAPI. Infrastructure: AWS, Terraform, Docker, GitHub Actions. Services: Zitadel, Vercel, Stripe, Meta." width="100%"></p>

## Architecture

This is the staging design. Production will be a second copy of the same Terraform module. Everything in AWS is in **ca-central-1**.

<p align="center"><img src="docs/readme/architecture.svg" alt="Writ's architecture. The browser and the Next.js web app reach a firewall and load balancer in AWS, which lead to Zitadel and the Go API. The API and a background worker share a PostgreSQL database. Outgoing traffic leaves through NAT to Meta, Stripe and customers' webhook endpoints." width="100%"></p>

| Part | What it does |
|---|---|
| **Web app** ([web](web)) | Draws the pages and calls the API as the signed-in user. It holds no business logic. Sign-in tokens stay on the server, in an encrypted cookie. |
| **API** ([api/cmd/server](api/cmd/server)) | All business logic, as one Go program divided into modules. |
| **Worker** ([api/cmd/worker](api/cmd/worker)) | Slow or outside work: email, imports, exports, posts, webhooks. Its queue ([River](https://riverqueue.com)) is in the same database, so a job is saved together with the change that caused it, or not at all. |
| **Zitadel** | The identity provider: accounts, passwords, passkeys and second factors. Self-hosted, with its own database. |
| **PostgreSQL** | All of Writ's data, under row-level security. |
| **Redis** | Counts requests for rate limiting. Nothing is lost if it is down. |
| **S3** | Imports, exports, pictures and case documents. GuardDuty scans documents before anyone can open them. |

## How tenants are kept apart

A request passes three checks, and the last one does not depend on the code being right:

```mermaid
sequenceDiagram
    participant W as Web app
    participant A as API
    participant D as PostgreSQL

    W->>A: GET /v1/tenants/{tenant_id}/people, with an access token
    A->>A: 1. Is the token genuine, and the account enabled?
    A->>D: 2. Is this person a member of the tenant?
    D-->>A: Yes, with the role "staff"
    A->>A: May staff read people?
    A->>D: Begin, and set app.tenant_id for this transaction
    A->>D: Query people
    D->>D: 3. Row-level security hides every other tenant's rows
    D-->>A: This tenant's people only
    A-->>W: 200
```

- Someone who is not a member gets **404**, not 403, so they cannot learn that the tenant exists.
- Tenant tables are only read through `database.WithTenant`. The API's database role cannot bypass row-level security.
- Every new tenant table needs a test proving that another tenant cannot read or write it.

See [decision 0002](docs/decisions/0002-database-roles-and-tenant-isolation.md) and [decision 0005](docs/decisions/0005-tenants-and-tenant-context.md).

## What is where

```text
api/            Go
  cmd/          server, worker, migrate, purge and devtoken
  db/           database migrations
  internal/     one folder per module (contacts, cases, messaging, ...)
web/            Next.js
  messages/     every word on screen, in en.json and fr.json
  src/app/      pages
  src/lib/api/  the API client, generated
openapi/        the API contract: changes start here
infra/          Terraform for AWS, and Zitadel's setup
docs/           decisions, runbooks, proposals and the product plan
```

## Run it locally

**You need** [Docker](https://docs.docker.com/get-docker/) (running), [Go](https://go.dev/dl/) at the version in [api/go.mod](api/go.mod), [Node.js](https://nodejs.org) 24 or later, `make`, `curl`, `jq` and `openssl`. You do not need an AWS account.

Run everything from the repo root.

**1. Make the settings files**

```sh
cp .env.example .env
cp web/.env.example web/.env.local
npm --prefix web ci
```

**2. Start the database and Zitadel**

```sh
make db-up migrate
make zitadel-up      # about a minute the first time
make zitadel-seed    # prints settings for the next step
```

**3. Fill in the settings**

Copy what `make zitadel-seed` printed into the two files, replacing lines that are already there. Then set these:

| File | Setting | Value |
|---|---|---|
| `.env` | `ERASURE_KEY` | the output of `openssl rand -base64 32` |
| `.env` | `TENANT_SELF_SERVE` | `true`, so you can create a workspace |
| `web/.env.local` | `SESSION_SECRET` | another `openssl rand -base64 32` |

**4. Start Writ**, each in its own terminal:

```sh
make run                  # the API, http://localhost:8080 (its docs are at /docs)
make worker               # background jobs
npm --prefix web run dev  # the web app, http://localhost:3000
```

**5. Sign in** at <http://localhost:3000/en/app> as `admin@example.ca`. The password is `ZITADEL_ADMIN_PASSWORD` in [docker-compose.yml](docker-compose.yml).

Email, social media and payments are off by default. Each has a stand-in for development, explained in [.env.example](.env.example). If signing in does not work, see [docs/runbooks/zitadel-local.md](docs/runbooks/zitadel-local.md).

**Stop it** with `make zitadel-down db-down`. Your data is kept.

The local database is PostgreSQL with PostGIS, built from [api/db/postgres/Dockerfile](api/db/postgres/Dockerfile). If yours was made before PostGIS (migration 00086 says it is not installed), make it again as [docs/runbooks/geodata.md](docs/runbooks/geodata.md) explains, at the end. Maps need open data loaded first; the same runbook says how.

## Making a change

1. Branch from an up-to-date `main`.
2. If the API changes, edit [openapi/openapi.yaml](openapi/openapi.yaml) first, then run `make generate`. Never edit generated code.
3. Write the change and its tests.
4. Run the checks below, and open a pull request. CI runs them all.

| Check | Command |
|---|---|
| Go tests (need Docker) | `make test` |
| Go linter and known vulnerabilities | `make lint vuln` |
| Generated code is up to date | `make generate-check` |
| Web app | `npm --prefix web run typecheck`, then `lint`, `test` and `build` |
| Terraform | `make infra-check` |

**The rules that matter most** (the rest are in [CLAUDE.md](CLAUDE.md)):

- **Never log personal data**: no names, emails, phones, addresses or notes.
- **Never commit secrets.** Use `.env` locally and AWS Secrets Manager once deployed.
- **Use only fictional data** in tests, seeds and examples.
- **A module never reads another module's tables.** It calls that module's Go code.
- **Every word on screen is in English and French.** A test fails if one is missing.
- **Office and campaign data never mix.**
- **Nothing is deleted for good** except by the purge tool. Rows get a `deleted_at`.

## Infrastructure and deploys

```mermaid
flowchart LR
    PR[Pull request] --> CI[CI checks] --> M[Merge to main]
    M -->|when DEPLOY_ENABLED is true| B[Build API image, push to ECR]
    B --> G[Apply migrations] --> R[Roll out the API] --> K[Roll out the worker]
```

The web app is not part of this: it is hosted on Vercel and set up there.

- **A person applies Terraform**, always after reading the plan. Neither CI nor Claude ever does.
- **GitHub holds no AWS keys.** The deploy exchanges a short-lived GitHub token for a role that only `main` can use.
- **Staging is off at night and on weekends** to save money. It runs on weekdays, 8 a.m. to 8 p.m. Toronto time, and a deploy outside those hours fails without changing anything.

| Folder | What it is |
|---|---|
| [infra/bootstrap](infra/bootstrap) | The bucket for Terraform's state, made once |
| [infra/environments/staging](infra/environments/staging) | Staging's values |
| [infra/modules/environment](infra/modules/environment) | One whole environment, using the modules beside it |
| [infra/zitadel](infra/zitadel) | Zitadel's pinned version and local scripts |

## Where to read more

| To find out | Read |
|---|---|
| The project's rules, and how each feature works | [CLAUDE.md](CLAUDE.md) |
| Why something is the way it is | [docs/decisions](docs/decisions) |
| What Writ is for, and what comes next | [docs/product-plan.md](docs/product-plan.md) |
| What is left before launch | [docs/before-launch.md](docs/before-launch.md) |
| How to set up and run staging | [docs/runbooks/staging.md](docs/runbooks/staging.md) |
| How to get from an empty AWS account to the pilot | [docs/runbooks/pilot.md](docs/runbooks/pilot.md) |

The pictures on this page are drawn by [docs/readme/generate.py](docs/readme/generate.py). Change it and run it again when the architecture changes. The logos belong to their owners.
