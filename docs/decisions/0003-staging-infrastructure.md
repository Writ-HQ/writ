# 0003 — Staging infrastructure

Date: 2026-11-12

## Decisions

- **One `environment` module, instantiated per environment.** Staging is
  `infra/environments/staging`; production will be a sibling with its own
  values and state. Smaller modules (network, database, ecs-service,
  github-deploy) sit underneath.
- **State in S3** with versioning, encryption and S3 lock files, in a
  bucket created by `infra/bootstrap`. A person applies Terraform; CI and
  the deploy workflow never do.
- **Private by default.** Tasks and the database are in private subnets
  with no public addresses. Only the load balancer is public. The database
  accepts connections only from the tasks' security group.
- **One NAT gateway in staging** to save about 33 USD a month. Production
  should use one per zone (`single_nat_gateway = false`).
- **TLS to the database is required and verified.** RDS refuses
  unencrypted connections (`rds.force_ssl`). The API image carries the RDS
  certificate authorities and connects with `sslmode=verify-full`.
- **Database passwords never enter Terraform state.** They are generated
  as ephemeral values and written to Secrets Manager with write-only
  arguments (Terraform 1.11 or later). The RDS admin password is managed
  by RDS.
- **Three execution roles**, so the API can read only the `writ_app`
  credentials, the migration task only `writ_owner`'s, and the bootstrap
  task only the admin's.
- **Migrations ship in the API image** as `/migrate` and run as a one-off
  ECS task before each deploy. There is no "down" outside local
  development.
- **Roles are created by the same script everywhere.**
  `api/db/initdb/01-roles.sh` now also works for an admin that is not a
  superuser, as on RDS, and can be run again to rotate passwords.
- **Deploys change only the image.** The workflow registers a new revision
  of the latest task definition with the new image; Terraform ignores
  which revision a service runs. Image tags are the commit SHA and are
  immutable.
- **GitHub deploys through OIDC** with a role limited to this repository's
  `main` branch. It can push to the two ECR repositories, register and tag
  task definitions, run the migration task, update the three named
  services and pass only their roles. It cannot read secrets or run the
  bootstrap task.
- **web is defined but off.** While web is off, all traffic goes to the
  API; with it on, `/v1/*` goes to the API and the rest to web. The
  worker is on in staging (see "Later" below).

## Not verified yet

Nothing here has been planned or applied against a real AWS account. The
code is validated and plan-tested against a mocked provider only. To
confirm on first use: that RDS offers PostgreSQL 18 in ca-central-1, the
role script against real RDS (it was tested against a local non-superuser
admin), and the deploy workflow end to end.

## Follow-ups

- Pin the exact PostgreSQL 18.x version.
- Load balancer access logs and a WAF, before the pilot.
- Alarms on the API and the database (5xx rate, unhealthy targets,
  database CPU and storage). The alarms topic exists; the worker and the
  purge already use it.
- The budget is account-wide; filter by tag once production shares the
  account.
- The image is built for x86. Arm (Graviton) Fargate is about 20% cheaper.

## Later: the worker, Redis, the daily purge and the public pages

Added 2026-12-04, plan-tested only, never applied:

- **The worker runs in staging** (`worker_enabled`), with as many tasks
  as the API (none before the first image). The deploy workflow rolls it
  out after the API, with the same image, and registers a new purge
  revision. It gets `PUBLIC_API_URL` and `WEB_URL` for links.
- **Redis** (decision 0021): ElastiCache for Valkey 8, one
  `cache.t4g.micro` node in the private subnets, encrypted at rest and in
  transit (TLS required), reachable only from the tasks' security group,
  with a password. The password is generated as an ephemeral value and
  written through write-only arguments, like the database passwords, and
  the API gets `REDIS_URL` (`rediss://`) from Secrets Manager, never as
  plain text. No snapshots: the counters are worth nothing after a
  restart, and the API lets requests through while Redis is down. The
  API also gets `TRUSTED_PROXY_HOPS=1` (one load balancer in front).
  Valkey rather than Redis OSS: the same protocol and client, and cheaper
  on ElastiCache.
- **The daily purge**: `/purge retention` as writ_owner, with its own
  execution role that reads only the owner URL, started by EventBridge
  Scheduler at 03:30 America/Toronto. The schedule names the task family
  without a revision, so it runs whatever the last deploy registered.
  The scheduler's role may only run that family in this cluster and pass
  its two roles.
- **ERASURE_KEY** (decision 0021): Terraform creates an empty secret,
  `writ/<environment>/app/erasure-key`, and passes it to the API, the
  worker and the purge (`purge erase` needs it). A person puts the value
  once and backs it up apart from the database; Terraform never
  generates it, so it is in no plan or state file, and destroying the
  secret is refused. Meta's secrets and `SOCIAL_TOKEN_KEY` are not passed
  yet: they wait for Writ's Meta app.
- **Alarms**: an SNS topic per environment, emailed to `alarm_emails`
  (the budget addresses by default). It receives: a purge that stopped
  with an error (an EventBridge rule on the task's exit code), a purge
  the scheduler could not start, jobs that failed for good or worker
  errors (a log metric filter: River's "Job errored" and "Job panicked"
  lines, and ERROR), and no worker task running.
- **The public pages**: `web_url` (the web app's origin) gives the API
  `WEB_URL` for CORS and the worker its links; `mail` now needs it. The
  web app must be built with `NEXT_PUBLIC_API_URL` set to the output
  `public_api_url`; the web app is not deployed by Terraform or the
  workflow yet.
