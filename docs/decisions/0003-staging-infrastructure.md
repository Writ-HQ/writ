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
- Load balancer access logs and a WAF, before the pilot. Written; see
  the update at the end.
- Alarms on the API and the database (5xx rate, unhealthy targets,
  database CPU and storage). Written; see the update at the end.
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

## Update: access logs, a firewall and service alarms

Added 2026-12-04 for issue #80, plan-tested only, never applied. New
files in `infra/modules/environment` (`alb_logs.tf`, `waf.tf`,
`service_alarms.tf`, `variables_edge.tf`), so that other changes to the
module stay apart.

- **Load balancer access logs** go to a bucket of their own,
  `writ-<environment>-alb-logs-<account id>`, under `alb/`: public access
  blocked, objects owned by the bucket (no ACLs), TLS only, no versions,
  deleted after 90 days (`alb_access_logs_retention_days`, 7 to 365).
  Encrypted with SSE-S3, because that is the only encryption ELB access
  logs support. The bucket policy lets the service principal
  `logdelivery.elasticloadbalancing.amazonaws.com` put objects under this
  account's folder, for load balancers in this account and region
  (`aws:SourceArn`). AWS now documents that policy for every region; the
  older one naming the region's ELB account (985666609251 for
  ca-central-1) still works but is called legacy.
- **The access logs are personal data.** Every line has the client's IP
  address and the full URL with its query string, which includes
  unsubscribe tokens and, when Meta first verifies the webhook, its verify
  token. Nobody gets read access through Terraform; they are for
  investigating incidents, and they stay in ca-central-1.
- **AWS WAF**, a regional web ACL on the load balancer, allowing by
  default, with in order: a rate limit per client address (3,000 requests
  in five minutes, `waf_rate_limit`; generous, because an office's staff
  share one address and the API already limits per user), the Amazon IP
  reputation list, known bad inputs, the core rule set, the SQL injection
  rule set, and two rules of ours on labels from the core rule set. About
  1,200 WCUs, under the 1,500 included in the base price.
  `waf_mode = "count"` makes every rule only count (staging starts
  there); `waf_enabled = false` removes it.
- **What it must not block**, and how:
  - *Meta's webhook* (`/v1/webhooks/meta`): constituents' messages as
    JSON, which body rules can misread and which Meta will not resend
    forever. The API checks Meta's signature first, so the core and SQL
    injection groups skip this path (by a scope-down on an anchored,
    untransformed path pattern: an encoded variant is inspected).
  - *CSV uploads* (`POST /v1/tenants/{id}/imports`, and the web app's
    import page, whose server action carries the file): the same two
    groups skip these paths. Owners and admins only, and the file is data.
  - *Bodies over 8 KB*: the core rule set's `SizeRestrictions_BODY` would
    block every mailing draft over 8 KB (drafts hold 50,000 characters)
    and long French notes. It only counts; our `OversizeBody` rule blocks
    its label everywhere except the signed-in paths (`/v1/tenants/{id}/`,
    `/en/app`, `/fr/app`) and the webhook, where the API refuses a
    request without a token before reading its body and checks each
    field's limit. The public endpoints (signup, unsubscribe,
    invitations) keep the 8 KB limit.
  - *One-click unsubscribe* (RFC 8058) is posted by mail providers'
    servers, which need not send a User-Agent: `NoUserAgent_HEADER` only
    counts, and our `NoUserAgent` rule blocks its label except on
    `/v1/unsubscribe`.
  - *The web app's server* calls the API through the load balancer from
    the NAT gateway's address for every user at once, so the rate rule
    does not count the NAT addresses (an IP set from the network
    module's new `nat_public_ips` output).
  - *SES bounces and complaints* arrive SNS -> SQS and the worker polls
    the queue; nothing comes through the load balancer.
  - The public signup, confirmation, unsubscribe and invitation pages
    send small JSON bodies and short query strings; the core rule set's
    limits (2 KB query string, 10 KB cookies; the session cookie stays
    under 4 KB) leave room.

  A rule group's body rules see only the first 8 KB of a body on an
  ALB. The rules are inline in `aws_wafv2_web_acl`, so that the plan
  tests can read them; the provider suggests `aws_wafv2_web_acl_rule`
  for large rule sets, which we do not need yet.
- **WAF logs go to CloudWatch Logs** (`aws-waf-logs-<name>`, the prefix
  WAF requires; 90 days, `waf_log_retention_days`) rather than S3: no
  second bucket and policy, the WAF console's logging insights and Logs
  Insights work on it directly, and the volume is small because only
  requests a rule blocked or counted are kept (the access logs have
  every request). They are personal data too (IP addresses, headers), so
  the Authorization and Cookie headers and the query string are
  redacted. The log group has its own resource policy for
  `delivery.logs.amazonaws.com`, rather than WAF adding to the shared
  account-wide one.
- **Service alarms**, to the alarms topic, with recovery emails: 5xx rate
  from the targets and from the load balancer itself (over 5% in five
  minutes, in two periods of three, judged only from 20 requests; the
  load balancer's own errors are added to RequestCount, which leaves out
  requests it turned away), unhealthy targets (Minimum over 0, as AWS
  recommends), no healthy target while tasks should run, database CPU
  (over 80% for 15 minutes), free storage (under 2 GB), freeable memory
  (under 100 MB), and Redis memory (over 80%). All thresholds are
  variables. The database module gains an `identifier` output for the
  alarms' dimension.

Not verified, because nothing touched AWS: that ELB writes its test file
with this bucket policy, that WAF accepts the web ACL as written (regex
syntax, nesting, capacity), that the redaction and log filter behave as
documented, the alarms' metric math against real metrics, and which
legitimate requests the managed rules would still catch (the reason
staging starts in count mode; see the runbook).

## Update: a cheaper staging

Added 2026-12-04 for issue #81, plan-tested only, never applied. Staging
was estimated at about 140 USD a month; with these changes about 80
(runbooks/staging.md, "Cost"). Each change is a variable of the
environment module (`variables_costs.tf`) whose default keeps an
environment as it was; staging opts in, production keeps the defaults.

- **A NAT instance instead of the NAT gateway** (`nat_instance`): one
  t4g.nano running fck-nat in the first public subnet, with an Elastic
  IP, the private subnets' default routes pointing at its interface
  (`modules/network/nat_instance.tf`). Its security group admits only the
  private subnets' ranges; no SSH, key pair or instance role; IMDSv2;
  encrypted disk; EC2 automatic recovery. Written as plain resources
  rather than with the fck-nat Terraform module (RaJiska/fck-nat 1.6.1),
  because that module's security group admits the whole VPC, it adds an
  Auto Scaling group, an instance role and a second provider (cloudinit),
  and a single recoverable instance is enough for staging. The image is
  found by name, pinned to one fck-nat release (1.4.0, account
  568608671756), and a newer image never replaces the running instance by
  itself; replacing it is a deliberate step in the runbook. The cost: one
  zone, and minutes without outbound traffic when it recovers or is
  replaced. The WAF's rate rule still exempts its address (the network
  module's `nat_public_ips`).
- **Graviton tasks** (`cpu_architecture`, every task including the
  migration, purge and role bootstrap). The API image cross-compiles: the
  Dockerfile's build stages run on the builder's platform and Go builds
  for the target (no CGO, no QEMU); distroless static and postgres:18-alpine
  are published for arm64. The deploy workflow reads the architecture
  from the API's task definition and builds for it, tagging
  `<commit>-arm64` or `-amd64`: a deploy is right whichever order
  Terraform and the merge happen in, and each tag holds one image rather
  than a multi-architecture index (whose untagged child images the ECR
  lifecycle rule would count). CI builds both. **Production should
  follow** (about 20% cheaper for the same CPU and memory) after staging
  has run on Graviton for a few weeks; it is in before-launch.md. There
  is no web image yet; when there is, it needs the same treatment.
- **The worker on Fargate Spot** (`worker_spot`): the cluster gains the
  FARGATE and FARGATE_SPOT capacity providers (no default strategy; the
  other services and one-off tasks keep their launch type), and the
  worker's service uses FARGATE_SPOT. AWS supports Graviton on Fargate
  Spot since September 2024. A Spot interruption sends SIGTERM two
  minutes before the task stops; the worker drains for up to 60 seconds
  (decision 0019), and its `stopTimeout` is now 90 seconds
  (`worker_stop_timeout_seconds`) everywhere, production included,
  because ECS's default of 30 cut the drain short: a deliberate exception
  to "defaults keep production as it was". A job still running is
  rescued and retried by River. While Spot has no capacity the worker
  waits, and its alarm says so.
- **Off outside working hours** (`office_hours`): weekdays 08:00 to 20:00,
  America/Toronto, as the issue proposed. The services are scaled to zero
  and back by Application Auto Scaling scheduled actions (in the
  ecs-service module, `schedule`), which own the task count afterwards
  (the scalable target ignores later changes to its minimum and maximum).
  The database is stopped at 20:15 and started at 07:30 by EventBridge
  Scheduler's universal targets (`aws-sdk:rds:stopDBInstance` and
  `startDBInstance`), with a role that may do only that to this instance,
  in a schedule group of their own so that their failures do not raise
  the purge's alarm. RDS restarts a stopped instance after seven days;
  the weekday stop puts it back. Backups and maintenance move into the
  day (`db_backup_window`, `db_maintenance_window`; a precondition
  refuses `office_hours` with the night-time defaults). Redis stays on,
  so rate limiting is still tested; the load balancer, WAF and NAT cannot
  usefully stop.
- **The purge moves into working hours** rather than pausing: 08:30 on
  weekdays, after the database and services are up. Pausing would leave
  the retention job untested in the one environment where it runs on a
  schedule; a deadline slipping by a weekend does not matter with
  fictional data.
- **Alarms are muted, not disabled, while staging is off**, with
  CloudWatch alarm mute rules (provider 6.41 or later, so the constraint
  is now `~> 6.41`): 19:55 to 08:20 on weeknights and Friday 19:55 to
  Monday 08:20, for the load balancer, worker and database alarms. Unlike
  disabling actions on a schedule, a mute rule compares each alarm's state
  at the end of the window with its state at the start and sends the
  message then if they differ, so a morning start that failed still
  emails at 08:20 and a normal night sends nothing.
- Terraform must be applied in working hours (a stopped instance cannot
  be modified; an apply at night would raise the services' task counts),
  and a merge at night fails at the migration and deploys nothing. Both
  are in the runbook, with commands to turn staging on by hand.
- **The WAF stays** (`waf_enabled`), about 12 USD of the remaining 80:
  staging is where its rules are tuned in count mode before production.

Not verified, because nothing touched AWS: the universal target's input
spelling (`DbInstanceIdentifier`, as AWS SDK-style examples use; the RDS
API calls it `DBInstanceIdentifier`), the fck-nat image name in
ca-central-1, the mute rules' behaviour at the end of a window, the
first switch of the running worker service to a capacity provider
strategy (the provider asks for a new deployment, which the module
forces), and the cost figures, which are estimates.

## Update: no Redis until the pilot, and lower budget alerts

Added 2026-12-13, before the first apply. Staging starts with
`redis_enabled = false`, saving about 13 USD a month while only the team
uses it: the API runs without rate limits, as it does without
`REDIS_URL`. It is turned on before the pilot's first office signs in
(runbooks/pilot.md, step 1). The budget's alerts move from 50, 100 and
150 USD to 20, 40 and 60, so that anything left running by mistake is
noticed early. The firewall stays: staging is where its rules are tuned.
