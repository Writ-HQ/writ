# 0033: Self-hosted Zitadel in ca-central-1

Status: **Accepted 2026-12-04** by the product owner, with the
recommendations below and the answers under "Open questions" (issue #86).

Date: 2026-12-04

Development signs people in through Zitadel Cloud, in a US region
(decision 0004). This note decides how Writ runs its own Zitadel in AWS
ca-central-1, beside the infrastructure in decision 0003, for staging and
production.

## Why

- **Sign-in data is personal data.** Zitadel holds every staff member's
  and volunteer's name, email address, phone (if given), second factors
  and sign-in history. The project rule is that all data stays in
  ca-central-1, and the landing page says supporter data never leaves
  Canada. A US-hosted identity provider breaks both.
- **It is a before-launch item** (`docs/before-launch.md`, "Zitadel is
  self-hosted in AWS ca-central-1"), and the issuer URL changes with it,
  so it is cheapest to do before the pilot, while there are no real users.
- Self-hosting keeps the data, the backups and the keys in our own
  account, and leaves one fewer subprocessor to name.

## Decision in brief

1. Zitadel **v4.21.0** (latest on 2026-12-01; pinned, by digest in ECR),
   as **one ECS Fargate service per environment**, each task running two
   containers: the Zitadel API and the Login V2 UI.
2. **Its own hostname** (`auth.<domain>`, for example
   `auth.staging.example.ca`) on the **existing load balancer**, by
   host-based listener rules, with its own ACM certificate added to the
   HTTPS listener. Target groups speak HTTP/1.1; no native gRPC from
   outside.
3. **Its own small RDS PostgreSQL 18 instance per environment** (the
   issue's proposal), not a database on Writ's instance.
4. Init, setup and start are **separate**: a one-off role bootstrap task,
   a one-off `init schema` task, a one-off `setup` task on every version
   change, and the service runs `start`.
5. **Masterkey in Secrets Manager**, put there by a person, never in
   Terraform state, and backed up offline like `ERASURE_KEY`.
6. Zitadel's own emails go **through SES in ca-central-1** (SMTP), from
   Writ's verified domain.
7. **Start fresh** before the pilot rather than migrating from Zitadel
   Cloud, then delete the Cloud instance.

## How Zitadel runs

### Image and version

- Official images `ghcr.io/zitadel/zitadel` and
  `ghcr.io/zitadel/zitadel-login`, **same version for both**, v4.21.0
  today. Licence: AGPL-3.0 (see Risks).
- Writ builds one thin image, `FROM ghcr.io/zitadel/zitadel@sha256:...`
  plus the RDS certificate bundle (so Zitadel can connect with
  `sslmode=verify-full`, as Writ does; the upstream image has no RDS
  authorities). The login image is copied to ECR unchanged. Both live in
  Writ's ECR, so tasks never pull from ghcr.io at start-up and the
  version is pinned by digest, not by tag.
- The version is one Terraform variable (`zitadel_version`); the image
  digests are recorded next to it.

### The task: API and Login V2 together

- Since v4 a new instance uses **Login V2** by default
  (`DefaultInstance.Features.LoginV2.Required: true`), a separate Next.js
  container (`zitadel-login`). Login V1 is still supported, but V2 is
  where Zitadel is going and moving later would mean a cutover with real
  users. V2 ships French (`locales/fr.json`).
- The login container talks to the API over **native gRPC (HTTP/2,
  h2c)**. An ALB target group cannot carry that (see below). So the two
  run **in the same task**: the login reaches the API at
  `http://localhost:8080`, with
  `CUSTOM_REQUEST_HEADERS=Host:auth.<domain>,X-Forwarded-Proto:https`,
  exactly as Zitadel's own compose file does it.
- Sizing: one task of 0.5 vCPU and 1.5 GB (Zitadel needs about 512 MB;
  password hashing is the CPU-heavy part, and the pilot has tens of
  users, not thousands). Raise it if sign-ins are slow.
- The service runs `zitadel start --masterkeyFromEnv` with:
  - `ZITADEL_EXTERNALDOMAIN=auth.<domain>`, `ZITADEL_EXTERNALPORT=443`,
    `ZITADEL_EXTERNALSECURE=true`, `ZITADEL_TLS_ENABLED=false` (TLS mode
    "external": the load balancer terminates TLS);
  - `ZITADEL_DATABASE_POSTGRES_DSN` from Secrets Manager;
  - `ZITADEL_SERVICEPING_ENABLED=false`. Service Ping is **on by
    default** and sends the instance's domains, version and resource
    counts to Zitadel's servers; that has no place in a Canada-only
    system.
  - Logs as JSON on stderr (`ZITADEL_INSTRUMENTATION_LOG_STDERR=json`)
    to CloudWatch, **without the `request` stream** (request logs carry
    client addresses; the ALB access logs already have them), and the
    access log (`LogStore.Access.Stdout`) left off. Read real log lines
    before go-live for anything personal and mask its keys
    (`ZITADEL_INSTRUMENTATION_LOG_MASK_KEYS`).
  - Tracing and metrics exporters off (the defaults).
- The login container gets `ZITADEL_API_URL=http://localhost:8080`,
  `NEXT_PUBLIC_BASE_PATH=/ui/v2/login`, `ZITADEL_SERVICE_USER_TOKEN` (the
  login client's PAT) and `ZITADEL_SESSION_COOKIE_SECRET` (at least 32
  characters; set it, because without it the cookie key is derived from
  the PAT and rotating the PAT signs everyone out of the login UI).
- **Its own security group** (`zitadel-tasks`): in from the load
  balancer on 8080 and 3000; out to its database, to 587 for SES SMTP,
  and 443 for ECR, Secrets Manager and CloudWatch through the NAT. Writ's
  task security group cannot reach Zitadel's database.
- No Redis cache: optional in Zitadel and not needed at this size.

### Load balancer, hostname and certificate

- **Same ALB, new host.** Two new listener rules, before the existing
  `/v1/*` rule:
  1. host `auth.<domain>` and path `/ui/v2/login` or `/ui/v2/login/*` →
     login target group (port 3000);
  2. host `auth.<domain>`, path `/` → redirect to `/ui/v2/login/` (the
     compose setup rewrites `/` to the login; an ALB redirect does the
     same job);
  3. host `auth.<domain>` → Zitadel target group (port 8080).
- **A second ACM certificate** for `auth.<domain>`, DNS-validated like
  the first, attached with `aws_lb_listener_certificate` (SNI). The API's
  certificate is not replaced.
- **HTTP/1.1 target groups.** Zitadel's docs ask for a proxy that
  supports HTTP/2 to the upstream, because Zitadel "uses HTTP/2 for all
  its connections" and gRPC needs it. AWS documents that an ALB target
  group with protocol version HTTP/2 or gRPC **refuses HTTP/1.1
  requests** (its table: "HTTP/1.1 request, HTTP/2 protocol version:
  Error"). Browsers, the OIDC libraries in the web app and Go's HTTP
  client may each arrive as HTTP/1.1, so the target groups stay at the
  default, HTTP/1.1. Zitadel's server accepts HTTP/1.1 next to h2c, and
  everything Writ uses works over it: OIDC discovery, authorize, token,
  userinfo, keys, device authorization, end session, revoke, the console
  (Connect / gRPC-web) and the login UI. **Native gRPC clients from
  outside are not offered** (for example the Zitadel Terraform provider
  or gRPC SDKs). If they are wanted later: a third target group with
  protocol version gRPC, chosen by a `content-type: application/grpc`
  header rule. To confirm on first apply.
- **Health checks**: Zitadel target group `GET /debug/ready` (Zitadel's
  readiness endpoint; `/debug/healthz` is the liveness one), matcher 200;
  login target group `GET /ui/v2/login/ready`. Zitadel's Helm chart sends
  the external domain as `Host` on its probes; an ALB health check sends
  the target's IP. **To confirm on first apply** that `/debug/ready`
  answers 200 without the instance's host; if not, use a container health
  check with `/app/zitadel ready` (as the compose file does) and a plain
  TCP-level check on the target group.
- **WAF.** The web ACL in front of the ALB covers the new host. The core
  rule set may misread login and console bodies (passwords, Connect
  binary bodies), so staging's count mode is where to find out. Before
  production blocks, decide per rule as was done for the webhook and
  imports, and consider a tighter rate limit on
  `/oauth/v2/token` and `/ui/v2/login/*` (Zitadel's own defence is only a
  tarpit that delays repeated failed checks).
- **Writ's API and web app reach Zitadel by its public name**, through
  the NAT and the ALB, because the issuer in every token must be
  `https://auth.<domain>`. The WAF's rate rule already ignores the NAT
  addresses.

### Init, setup and start on ECS

Zitadel separates three phases. `init` runs once in the instance's life,
`setup` runs on **every new version** (it migrates the database and, the
first time, creates the instance), and `start` serves traffic. Both
`init` and `setup` are idempotent. On ECS:

1. **`zitadel-bootstrap-db`** (one-off, a person runs it): `psql` as the
   RDS admin creates the role `zitadel` and the database `zitadel`
   owned by it. Zitadel's docs describe this "manual provisioning" for
   managed databases where there is no real superuser, which is RDS. Same
   pattern and image as Writ's `bootstrap-roles` task (decision 0003).
2. **`zitadel-init`** (one-off, once): `zitadel init schema` as the
   `zitadel` role. Creates the `eventstore`, `projections` and `system`
   schemas. No admin credentials.
3. **`zitadel-setup`** (one-off, the first time and before every version
   change): `zitadel setup --masterkeyFromEnv --init-projections=true`,
   with the same external domain settings as the service (some, like
   `ExternalDomain`, only take effect during setup). The first run
   creates the instance from `FirstInstance` and `DefaultInstance`:
   - the first administrator (`zitadel-admin`), with a generated password
     read from Secrets Manager and `PASSWORDCHANGEREQUIRED=true`;
   - the **login client** machine user and its PAT, written to
     `ZITADEL_FIRSTINSTANCE_LOGINCLIENTPATPATH` on a task-local volume. A
     second container in the same task (the AWS CLI image), waiting on
     the first with `dependsOn: SUCCESS`, copies the file into its
     Secrets Manager secret. Fallback, as Zitadel documents for
     existing installations: create the machine user and PAT by hand in
     the console and put it in the secret;
   - instance defaults, so the instance starts right: Force MFA on,
     registration off, access tokens one hour
     (`ZITADEL_DEFAULTINSTANCE_OIDCSETTINGS_ACCESSTOKENLIFETIME=1h`; the
     default is 12 hours), refresh token expiry and idle expiry at least
     12 hours, languages English and French.
4. **The service** (`start`) only after setup has finished. Starting is
   fast; with `--init-projections=true` the projections are already
   caught up.

### Scaling

The binary is stateless; all state is in the database. Staging runs one
task. Production runs two, in two zones, with minimum healthy 100% so a
deploy never drops sign-in. Autoscaling on CPU later if hashing shows.

## Its database (the open decision)

**Recommendation: its own small RDS instance per environment**, from
Writ's existing `modules/database` (`writ-<env>-zitadel`, database
`zitadel`, PostgreSQL 18, `rds.force_ssl`, encrypted, private, deletion
protection, final snapshot).

Why, against a second database on Writ's instance:

- **Isolation of the identity system.** Sign-in is the front door to
  every tenant. On a shared instance, a runaway import, export or
  retention purge (CPU, connections, IOPS on a `db.t4g.micro`) takes
  sign-in down with it, and Zitadel's event store growth eats Writ's
  storage alarm. Separate instances fail separately.
- **Smaller blast radius for credentials.** The RDS admin of Writ's
  instance could read Zitadel's database and the reverse. Separate
  instances, separate admin secrets, separate security groups: the
  Writ API's security group cannot reach Zitadel's database at all.
- **Restore is per instance.** RDS point-in-time restore restores a whole
  instance. Undoing a bad Writ migration on a shared instance would also
  roll back Zitadel (losing new accounts, password changes and second
  factors enrolled since), and the reverse.
- **Upgrades on their own clock.** Zitadel supports PostgreSQL **14 to
  18**. Writ is on 18 today, so the versions agree, but Writ moving to 19
  before Zitadel supports it, or a Zitadel release needing a maintenance
  window, would block the other on a shared instance.
- **Cost** is the price: a `db.t4g.micro` with 20 GB gp3 is about
  US$15 a month single-AZ, about US$30 multi-AZ (see Costs).

If the product owner chooses the shared instance instead, the Terraform
needs: a `zitadel` role and database made by the bootstrap task on
Writ's instance, `ALTER ROLE zitadel CONNECTION LIMIT 20`, an ingress
rule from the Zitadel tasks' security group, the DSN in its own secret,
backups by `pg_dump` per database (PITR cannot restore one database),
and a runbook note that every Writ database restore must consider
Zitadel. Nothing in Writ's goose migrations or roles would touch it.

## Secrets

All in Secrets Manager under `writ/<env>/zitadel/`, each readable only by
the execution role that needs it (the three-role pattern of 0003):

| Secret | Made by | Read by |
|---|---|---|
| `masterkey` (exactly 32 characters) | a person, once | setup, service |
| `database-url` (DSN for the `zitadel` role, `verify-full`) | Terraform, ephemeral, write-only | init, setup, service |
| `role-password` | Terraform, ephemeral, write-only | bootstrap-db |
| RDS admin password | RDS (managed) | bootstrap-db |
| `first-admin-password` | Terraform, ephemeral, write-only | setup; a person once |
| `login-client-pat` | the setup task (or a person) | service (login container) |
| `login-cookie-secret` | Terraform, ephemeral, write-only | service (login container) |

- **The masterkey** is created as an empty secret, like `ERASURE_KEY`:
  the value is generated by a person
  (`tr -dc A-Za-z0-9 </dev/urandom | head -c 32`), put once, and stored
  in the operators' password manager apart from the database backups. It
  is never generated by Terraform, so it is in no plan or state file;
  destroying the secret is refused (`prevent_destroy`, 30-day recovery
  window).
- **If the masterkey is lost**: per Zitadel's docs, it AES-256-encrypts
  the other encryption keys, which protect the signing keys, users'
  one-time-password secrets, SMTP and identity provider credentials,
  among others, and "once ZITADEL has been initialized with a masterkey,
  it cannot be changed without losing access to encrypted data." In
  practice the instance is lost: a new instance, every user registers
  and enrols a second factor again, with new subject identifiers, and
  Writ's `users` rows would have to be re-linked by verified email.
  Backing it up is not optional.
- **The login client's PAT expires** on the date set at setup
  (`ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_PAT_EXPIRATIONDATE`): one year,
  with a calendar reminder; rotating it is a new PAT, the secret, and a
  redeploy. A **break-glass** machine user with `IAM_OWNER` and its own
  PAT, kept offline, is created in the runbook before anything else, as
  Zitadel advises.
- The SES SMTP password is typed into Zitadel's console, where Zitadel
  stores it encrypted (`smtpKey`); it is not kept in Secrets Manager.

## Email

Zitadel sends its own mail: email verification, password reset, initial
password / invitation, and one-time codes by email if that factor is
allowed.

- **Through SES's SMTP interface in ca-central-1**
  (`email-smtp.ca-central-1.amazonaws.com`, port 587, STARTTLS), from an
  address on the domain Writ already verifies for mailings (decision
  0028), for example `no-reply@<domain>`, with the name "Writ".
- SES SMTP credentials are derived from an **IAM user's long-lived access
  key** (SES does not accept temporary credentials for SMTP). A dedicated
  IAM user, made by hand like the rest of SES, with a policy allowing only
  `ses:SendRawEmail` from that one address (`ses:FromAddress`). Not made
  by Terraform, so the key never enters state. AWS now also recommends
  Mail Manager SMTP; compare before setting up.
- Zitadel cannot add SES's configuration-set header, so its mail is not
  in Writ's bounce pipeline. Keep the identity **without a default
  configuration set**, so these events never reach the worker's queue;
  bounces still land on the account's suppression list.
- Message texts in French: the instance allows `en` and `fr`, and the
  runbook checks each template in both, as for the login screens.

## Backups and restore

- **RDS automated backups with point-in-time restore**: 7 days in
  staging, 30 in production; deletion protection; a final snapshot. A
  manual snapshot before every Zitadel upgrade.
- Zitadel is event-sourced: everything can be rebuilt from
  `eventstore.events2`, and the binary is stateless, so the database is
  the whole backup. A restore needs the **same masterkey** and the same
  external domain.
- Restoring means: restore to a new instance, point the DSN secret at
  it, run setup, restart the service. Anything after the restore point is
  gone (new accounts, password changes, second factors enrolled); Writ's
  own data is untouched, and a user whose account vanished gets 401 and
  is invited again.
- **Test a restore on staging before the pilot**, as Zitadel's
  production checklist asks.
- Backups stay in ca-central-1. No cross-region copy (see open
  questions).

## Upgrades

- Zitadel releases often (seven v4.20 patch releases between 9 November
  and 1 December 2026). Watch the repository's releases and security
  advisories; take security fixes within a week, other patches monthly,
  minor versions after reading the notes.
- **Order**: staging first, a few days of use, then production. For each
  environment: manual snapshot → run `zitadel-setup` with the new image
  and wait for it to finish → update the service (both containers, same
  version) → check the smoke test's first calls.
- **Who runs it**: a manually started GitHub workflow, like the deploy
  workflow, which registers new revisions with the new image, runs the
  setup task, waits for it, then updates the service. Terraform ignores
  the revision a service runs, as for the API (decision 0003). A person
  bumps the version in Terraform in the same pull request.
- **No down migrations.** Going back means restoring the pre-upgrade
  snapshot. Zitadel's advice is to roll forward.

## Monitoring and alarms

To the existing alarms topic, with recovery emails:

- unhealthy targets and no healthy target, for both new target groups;
- 5xx rate on the `auth` host;
- Zitadel database CPU, free storage, freeable memory and connections;
- a log metric filter on Zitadel's ERROR lines;
- no Zitadel task running while one should.

Writ's API already turns an unreachable Zitadel into 503s
(`service_unavailable`), which its own 5xx alarm sees. Optional: a Route
53 health check on `https://auth.<domain>/debug/ready`.

## Staging and production

| | Staging | Production |
|---|---|---|
| Tasks | 1 | 2, in two zones |
| Database | `db.t4g.micro`, single-AZ | `db.t4g.small`, multi-AZ |
| Backups | 7 days | 30 days |
| WAF | count | block, after staging's review |
| Hours | with the rest of staging (#81) | always on |
| Domain | `auth.staging.<domain>` | `auth.<domain>` |

Each environment is its own instance with its own users. Staging is
never a copy of production.

**Staging's off-hours schedule (#81)**: Zitadel goes off with staging.
The scheduled scaling sets the Zitadel service to 0 with the API, web and
worker, and stops and starts its RDS instance with Writ's. Order at
start: both databases, then Zitadel, then the API (the API answers 503
until Zitadel's keys can be fetched, which is the designed behaviour).
While staging is off, nobody can sign in to staging, and developers
whose local setup uses staging's Zitadel cannot either (open question).
RDS starts a stopped instance by itself after seven days; #81 already
deals with that.

## Moving from Zitadel Cloud

**Recommendation: start fresh, do not migrate.** There are no real users
yet: the Cloud instance holds the team's test accounts. Migrating would
change every subject identifier anyway (Writ keys `users` on the
subject), and Zitadel's `mirror` command copies between databases we
control, not out of Cloud. After the self-hosted staging instance passes
the smoke test, **delete the Cloud instance**, so no copy of the team's
names and addresses stays in the US.

What changes in Writ, all configuration, no code:

- `OIDC_ISSUER`: `https://auth.<domain>` per environment (the staging
  Terraform can take it from the Zitadel module instead of a variable).
- `OIDC_AUDIENCE`: the new project's ID, known only after the project is
  created, so it stays a variable, set after first start (the API's first
  apply runs with no tasks anyway).
- The web app's `OIDC_CLIENT_ID` (a development and a production
  application, decision 0011) and `OIDC_DEVTOKEN_CLIENT_ID` (a native
  application with the device code grant). All with **JWT access
  tokens**, or the API rejects every request.
- MFA: Force MFA on in the login policy; `OIDC_REQUIRE_MFA` stays off
  until the authentication-method claim exists (decision 0004).
- Token lifetimes: access one hour; refresh expiry and idle expiry at
  least 12 hours (the web session's limit).
- Registration off while Writ takes waitlist signups.
- Rows in local and development databases keyed on Cloud subjects are
  stale; reset them. Staging's database has never been applied, so it
  has none.
- **Runbooks**: a new `docs/runbooks/zitadel.md` (issue #86, part 3:
  first start, break-glass user, organisation for administrators,
  project, applications, policies, SMTP, upgrade, restore); and
  `zitadel-smoke-test.md` and `zitadel-web-app.md` run again against
  the new instance, with their "confirm" items (audience, no `amr`,
  refresh for a PKCE web app, French login, sign-out without an ID
  token) checked afresh, because Login V2 and Cloud may differ.

## Costs

Rough monthly figures in USD for ca-central-1, on-demand, x86; check
them in the AWS Pricing Calculator before agreeing.

| | Staging, always on | Staging, #81 schedule | Production |
|---|---|---|---|
| Fargate (0.5 vCPU, 1.5 GB per task) | ~22 (1 task) | ~8 | ~43 (2 tasks) |
| RDS instance | ~13 (`t4g.micro`) | ~5 | ~53 (`t4g.small`, multi-AZ) |
| RDS storage, 20 GB gp3 | ~3 | ~3 | ~6 |
| Secrets Manager (6 secrets) | ~2 | ~2 | ~2 |
| Logs, alarms, ALB rules | ~2 | ~1 | ~4 |
| **Total** | **~42** | **~19** | **~108** |

Against a shared database: about US$15 less in staging and about US$55
less in production. Arm (Graviton) tasks, if #81 moves the rest of Writ
to them, take about 20% off the Fargate line, if both images are
published for arm64 (to confirm).

## Risks

- **We operate the identity provider.** Upgrades, security fixes, backups
  and the masterkey are ours. Mitigated by pinned versions, the upgrade
  workflow, alarms and a tested restore; it is the price of the data
  residency promise.
- **Masterkey loss** loses the instance (above). Two people hold it.
- **One ALB for everything.** An ALB or WAF mistake takes sign-in and
  the API down together; but either alone is useless without the other.
- **WAF false positives on the login** could lock people out. Staging
  counts first; production blocks only after review.
- **h2c and health checks behind an ALB** are reasoned from the docs,
  not tested: the first staging apply must confirm them (above).
- **Login V2 is younger than V1.** If a V2 bug blocks the pilot, the
  instance can switch to V1 (the feature flag), which needs no extra
  container. The break-glass PAT is for exactly this.
- **AGPL-3.0.** Running Zitadel unmodified (our image only adds a CA
  bundle) puts no source obligation on Writ. If we ever change Zitadel's
  or the login's code (for example a forked, branded login UI), we must
  offer that source to its users. Branding through Zitadel's settings is
  not a change to the code.
- **A long-lived IAM access key** for SES SMTP. Narrow policy, one
  address, rotated yearly.

## Open questions, answered (2026-12-04)

The product owner accepted the recommendations. Where the note gave none,
these were chosen:

1. **Database:** its own RDS PostgreSQL instance per environment.
2. **Domain names:** `auth.<domain>` and `auth.staging.<domain>`, with
   `<domain>` a Terraform variable set at apply time. The external
   domain is fixed at setup, so choose it before the first apply.
3. **Sender:** `no-reply@<domain>` by default (a variable), shown as
   "Writ".
4. **Local development:** a local Zitadel in docker-compose; Zitadel
   Cloud is retired once staging's instance runs, since staging's is
   off outside working hours.
5. **Production sizing:** `db.t4g.small` multi-AZ and two tasks from the
   first pilot day.
6. **Backups:** ca-central-1 only, as CLAUDE.md requires; no copies in
   ca-west-1.
7. **Login V2** from the start.

## What the Terraform will add (issue #86, part 2)

In `infra/modules/environment` (new files, so other changes stay apart),
with plan tests for staging and production shapes:

- `zitadel_*` variables: domain name, Route 53 zone, version and image
  digests, task size and count, database class, multi-AZ, backup days,
  WAF scope.
- ECR repositories `zitadel` and `zitadel-login`; a small Dockerfile for
  the thin Zitadel image (upstream plus RDS bundle), and the
  upgrade workflow that builds it and runs setup.
- The Zitadel database: `modules/database` again, with its own security
  group allowing only the Zitadel tasks and the bootstrap task.
- Secrets in the table above; the masterkey empty with
  `prevent_destroy`.
- Three execution roles (service, setup and init, bootstrap) and a task
  role for the setup task's PAT copier (`secretsmanager:PutSecretValue`
  on that one secret).
- Task definitions: `zitadel-bootstrap-db`, `zitadel-init`,
  `zitadel-setup` (with the PAT copier), and the service with two
  containers. `modules/ecs-service` learns several target groups per
  service and sidecar containers.
- Security group `zitadel-tasks`; ALB egress to it.
- ACM certificate for the auth host with DNS validation, listener
  certificate, Route 53 alias, two target groups, three listener rules.
- Alarms listed above.
- Staging: the off-hours schedule from #81 includes the Zitadel service
  and database; `oidc_issuer` from the module's output.
- Runbook `docs/runbooks/zitadel.md`, and the updates to the two
  existing runbooks.

Nothing is applied; `make infra-check` must pass.

## Implementation notes (issue #86, part 2)

What the Terraform found against Zitadel v4.21.0's own source, where it
differs from or settles something above:

- **`zitadel init zitadel`, not `init schema`.** v4.21.0's command for
  the schema step is `zitadel init zitadel`; current documentation names
  it `init schema` and keeps `zitadel` as an alias. The `zitadel-init`
  task runs `init zitadel`, which works on both.
- **Login V2's readiness path is `/ui/v2/login/ready`**, confirmed in the
  login's source (it also has `/ui/v2/login/healthy`). The login target
  group checks it; Zitadel's checks `/debug/ready`.
- **Both images are multi-arch** (linux/amd64 and linux/arm64), so
  staging's Zitadel runs on ARM64 like the rest of staging.
- **The upstream Zitadel image has no shell** (scratch), so the database
  role is created by a separate `zitadel-bootstrap-db` task from a
  Postgres image running `infra/zitadel/initdb/01-zitadel-role.sh`, the
  same script the local Postgres runs.
- **Three execution roles: service, setup, bootstrap.** `zitadel-init`
  runs under the setup role; the bootstrap role alone reads the admin
  password of Zitadel's database. The deploy role may run the setup task
  but never the bootstrap or init tasks (`other_task_families` in
  `modules/github-deploy`).
- **Firewall.** A rate rule limits POSTs to `/oauth/v2/token` and
  `/ui/v2/login/` to 300 per address per five minutes.
  `zitadel_waf_body_rules` decides whether the core and SQL-injection
  rule groups inspect the auth host: `skip` in production (the module
  default), `inspect` in staging, so its count mode shows what they
  would block on sign-ins.
- **Not yet confirmed on staging:** `/debug/ready` behind the ALB, the
  console over HTTP/1.1, the setup task's PAT copier writing the login
  token, and that log lines carry no personal data. These are in
  `docs/runbooks/zitadel.md`.

## Sources

Read on 2026-12-04:

- Zitadel, Production setup:
  <https://zitadel.com/docs/self-hosting/manage/production>
- Zitadel, Production checklist:
  <https://zitadel.com/docs/self-hosting/manage/productionchecklist>
- Zitadel, Requirements (PostgreSQL 14 to 18, HTTP/2 upstream):
  <https://zitadel.com/docs/self-hosting/manage/requirements>
- Zitadel, Database (manual provisioning, `init schema`):
  <https://zitadel.com/docs/self-hosting/manage/database>
- Zitadel, Update and scale (init, setup, start):
  <https://zitadel.com/docs/self-hosting/manage/updating_scaling>
- Zitadel, Configure (masterkey flags):
  <https://zitadel.com/docs/self-hosting/manage/configure/configure>
- Zitadel, TLS modes and HTTP/2:
  <https://zitadel.com/docs/self-hosting/manage/tls_modes>,
  <https://zitadel.com/docs/self-hosting/manage/http2>
- Zitadel, Ready and health endpoints:
  <https://zitadel.com/docs/apis/observability/health>
- Zitadel, Secrets (masterkey, 32 bytes, AES-256):
  <https://zitadel.com/docs/concepts/architecture/secrets>
- Zitadel, Kubernetes deployment (masterkey cannot be changed):
  <https://zitadel.com/docs/self-hosting/deploy/kubernetes>
- Zitadel, Docker Compose deployment and its files in
  `zitadel/zitadel/deploy/compose` (`docker-compose.yml`,
  `docker-compose.prodlike.yml`, `docker-compose.mode-external-tls.yml`):
  <https://zitadel.com/docs/self-hosting/deploy/compose>
- Zitadel, Login client and Adopt Login V2:
  <https://zitadel.com/docs/self-hosting/manage/login-client>,
  <https://zitadel.com/docs/self-hosting/manage/adopt-login-v2>
- Zitadel, Service Ping:
  <https://zitadel.com/docs/self-hosting/manage/service_ping>
- Zitadel, `cmd/defaults.yaml` at v4.21.0 (token lifetimes, Force MFA,
  registration, SMTP, Login V2, Service Ping, logging), the release list
  (v4.21.0, 2026-12-01) and `LICENSE` (AGPL-3.0):
  <https://github.com/zitadel/zitadel>
- Zitadel Helm chart (probes, h2c): <https://github.com/zitadel/zitadel-charts>
- AWS, ALB target groups, protocol version:
  <https://docs.aws.amazon.com/elasticloadbalancing/latest/application/load-balancer-target-groups.html>
- AWS, SES SMTP credentials:
  <https://docs.aws.amazon.com/ses/latest/dg/smtp-credentials.html>
