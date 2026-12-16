# Staging runbook

Staging runs in AWS ca-central-1 and is defined in `/infra`. Terraform is
always applied by a person. The deploy workflow changes only the running
image.

Commands below assume you are signed in with the AWS CLI
(`aws sso login`) and are in the repo root unless a step says otherwise.
Planning needs read-only access; applying, running the bootstrap task and
rolling back by hand need an administrator role.

## What is where

| Thing | Name |
|---|---|
| Terraform state | S3 bucket `writ-terraform-state-<account id>`, key `staging/terraform.tfstate` |
| ECS cluster | `writ-staging` |
| API service and task family | `writ-staging-api` |
| Migration task family | `writ-staging-migrate` |
| Worker service and task family | `writ-staging-worker` (Fargate Spot) |
| Daily purge task family and schedule | `writ-staging-purge`, schedule `writ-staging-purge-retention` in group `writ-staging` (08:30 Toronto time, weekdays) |
| Working hours | services' scheduled actions `writ-staging-<api, web, worker>-start` and `-stop` (Application Auto Scaling); database schedules `writ-staging-database-start` and `-stop` in group `writ-staging-office-hours`; alarm mute rules `writ-staging-off-hours-weeknights` and `-weekend` (see "Working hours") |
| NAT | EC2 instance `writ-staging-nat` (fck-nat, t4g.nano), security group `writ-staging-nat`; Terraform output `nat` |
| Redis | ElastiCache replication group `writ-staging-redis` (Valkey, one node); off until the pilot (`redis_enabled`, see "Cost") |
| Import and export files | S3 bucket `writ-staging-files-<account id>` (private; exports removed after 2 days, imports after 45; decision 0032) |
| Alarms | SNS topic `writ-staging-alarms`, emailed to `alarm_emails` (or the budget addresses) |
| Load balancer access logs | S3 bucket `writ-staging-alb-logs-<account id>`, under `alb/` (private; deleted after 90 days; personal data: client IP addresses) |
| Web application firewall | WAF web ACL `writ-staging` (regional, on the load balancer; staging starts in count mode), log group `aws-waf-logs-writ-staging` |
| Role bootstrap task family | `writ-staging-bootstrap-roles` |
| Logs | CloudWatch groups `/writ/staging/api`, `/writ/staging/worker`, `/writ/staging/purge`, `/writ/staging/migrate`, `/writ/staging/bootstrap/roles` |
| Secrets | `writ/staging/database/app-url`, `owner-url`, `role-passwords`, `writ/staging/redis/url`, `writ/staging/app/erasure-key` (set by hand), plus the RDS-managed admin secret |
| Deploy role | `writ-staging-github-deploy` |

## First-time setup, in order

### 1. Create the state bucket (once per AWS account)

```sh
cd infra/bootstrap
terraform init
terraform plan
terraform apply
```

Note the `state_bucket` output. This configuration keeps its own small
state in a local file, which is not committed and holds nothing secret. If
it is lost, recover with
`terraform import aws_s3_bucket.state <bucket name>`.

### 2. Configure staging

```sh
cd infra/environments/staging
cp backend.hcl.example backend.hcl            # set the bucket from step 1
cp terraform.tfvars.example terraform.tfvars  # domains, alert email, Zitadel audience
terraform init -backend-config=backend.hcl
```

Neither file is committed. Set `route53_zone_id` if the domain's DNS is in
Route 53; leave it out to add DNS records by hand.

The Zitadel issuer is no longer a setting: staging runs its own Zitadel at
`auth.staging.<base_domain>` (decision 0033), and the API's
`OIDC_ISSUER` comes from it. Choose `base_domain` before the first apply,
and follow `docs/runbooks/zitadel.md` (sections 1 and 2) for the first
apply: `zitadel_desired_count = 0` until the masterkey, images and setup
are in place. `oidc_audience` is the project ID from that instance: a
placeholder until its project exists (that runbook, sections 1 and 4).

### 3. Pin the PostgreSQL version

`main.tf` asks for `"18"`, which lets RDS choose the minor version. Find
the latest and pin it there before the first apply:

```sh
aws rds describe-db-engine-versions --engine postgres --region ca-central-1 \
  --query "DBEngineVersions[?starts_with(EngineVersion, '18')].EngineVersion" --output text
```

### 4. First apply, with no API tasks

There is no image yet, so start with zero tasks. With
`api_desired_count=0` the worker also runs no tasks and the daily purge
is paused:

```sh
terraform plan -var api_desired_count=0 -out staging.tfplan
terraform apply staging.tfplan
```

Read the plan before applying. The apply pauses at
`aws_acm_certificate_validation` until the certificate's DNS record
exists:

- With Route 53, Terraform creates the record and continues by itself.
- Otherwise, open the certificate in the ACM console (ca-central-1), add
  the CNAME it shows at your DNS provider, and the apply continues within
  a few minutes. Afterwards add a second CNAME pointing the staging host
  name at the `load_balancer_dns_name` output.

AWS emails every alarm address (and the budget addresses, when
`alarm_emails` is empty) to confirm its subscription to the alarms topic.
Confirm them, or alarms reach no one.

When access logs are turned on, Elastic Load Balancing writes a test file
to prove it can. Check that it is there; if the apply failed at `aws_lb`
with "Access Denied" for the bucket, the bucket policy is wrong (see
"Load balancer access logs" below):

```sh
aws s3 ls --region ca-central-1 \
  "s3://$(terraform output -raw alb_access_logs_bucket)/alb/AWSLogs/$(aws sts get-caller-identity --query Account --output text)/ELBAccessLogTestFile"
```

### 5. Create the database roles

Migrations create `writ_owner` and `writ_app`'s tables but not the roles
themselves. A one-off task creates the roles, connecting as the RDS admin:

```sh
terraform output -raw bootstrap_roles_command   # prints the command; run it
```

Then check that it succeeded (exit code 0), using the task ARN it printed:

```sh
aws ecs describe-tasks --region ca-central-1 --cluster writ-staging --tasks <task arn> \
  --query 'tasks[0].containers[0].{exit:exitCode,reason:reason}'
aws logs tail /writ/staging/bootstrap/roles --region ca-central-1
```

The task runs `api/db/initdb/01-roles.sh`, the same script local
development and the tests use. It is safe to run again. The deploy
workflow cannot run it.

### 5b. Put the erasure key

The API, the worker and the purge refuse to start without `ERASURE_KEY`
(decision 0021). Terraform creates the secret empty; put the value once,
and keep a copy somewhere other than the database's backups (a password
manager the operators share, for example):

```sh
key=$(openssl rand -base64 32)
aws secretsmanager put-secret-value --region ca-central-1 \
  --secret-id "$(terraform output -raw erasure_key_secret_name)" --secret-string "$key"
# Store $key in the operators' password manager now, then:
unset key
```

Never put a new value in it afterwards: erased people's fingerprints
would stop matching. Changing it follows the rotation in decision 0021.

### 6. Connect GitHub and deploy

```sh
gh variable set AWS_DEPLOY_ROLE_ARN --body "$(terraform output -raw github_deploy_role_arn)"
gh variable set DEPLOY_ENABLED --body true
gh workflow run deploy-staging.yml --ref main
```

The deploy workflow does nothing until `DEPLOY_ENABLED` is exactly
`true`; before that every run is skipped. To stop deploys at any time,
`gh variable delete DEPLOY_ENABLED`.

The workflow pushes the image, runs migrations and updates the service,
which still has zero tasks.

### 7. Start the API, the worker and the purge

```sh
terraform plan -out staging.tfplan    # api_desired_count returns to 1
terraform apply staging.tfplan
curl https://<staging host name>/readyz
```

This starts one API task and one worker task and turns on the daily
purge. Run the deploy workflow once more by hand so that the worker and
the purge carry the deployed image (the first deploy ran while they had
none): `gh workflow run deploy-staging.yml --ref main`. Then run the
purge once to check it:

```sh
aws scheduler get-schedule --region ca-central-1 --group-name writ-staging \
  --name writ-staging-purge-retention --query State
aws logs tail /writ/staging/purge --region ca-central-1 --since 1d
```

## Turning on Meta and webhooks

Both are off until set: Terraform's `meta` (the inbox and posts through
Meta's Graph API, decisions 0024 and 0029) and `webhooks_enabled`
(outgoing webhooks, decision 0059). Each creates empty secrets that a
person fills **before** the services restart with them: an ECS task
cannot start with a secret that has no value, and the API refuses half
a Meta setup.

1. In `terraform.tfvars`, set `meta = { app_id = "<the Meta app's id>" }`
   and/or `webhooks_enabled = true`. Plan and apply with the services
   stopped, so nothing starts before the secrets have values:

   ```sh
   terraform plan -var api_desired_count=0 -out staging.tfplan
   terraform apply staging.tfplan
   terraform output meta_secret_names
   terraform output webhook_secret_key_secret_name
   ```

2. Fill each secret, keeping a copy in the operators' password manager:

   | Setting | Value |
   |---|---|
   | `META_APP_SECRET` | the app's secret, from the Meta app dashboard (App settings → Basic) |
   | `META_VERIFY_TOKEN` | `openssl rand -hex 32`; give Meta the same value when its webhook is set up |
   | `SOCIAL_TOKEN_KEY` | `openssl rand -base64 32` |
   | `WEBHOOK_SECRET_KEY` | `openssl rand -base64 32` |

   ```sh
   aws secretsmanager put-secret-value --region ca-central-1 \
     --secret-id <name from the outputs> --secret-string "$value"
   ```

   `SOCIAL_TOKEN_KEY` and `WEBHOOK_SECRET_KEY` seal what the API stores
   (Pages' tokens, endpoints' signing secrets). Never put a new value in
   either afterwards: every account would have to be connected again,
   and every endpoint made again.

3. Plan and apply again without `-var api_desired_count=0`. The API and
   the worker start with the settings. Meta's webhook is
   `https://<staging host name>/v1/webhooks/meta`, with the verify token
   from step 2. The web app needs the same `META_APP_ID` (Vercel's
   settings, or the web service when `web_enabled`).

## Turning on own mailboxes

Team members may send their invitations from their own mailboxes
(decision 0086) once Terraform's `own_mailboxes_enabled` is true and
`MAILBOX_SECRET_KEY` has a value. It also lets the tasks reach mail
servers on ports 465 and 587.

1. In `terraform.tfvars`, set `own_mailboxes_enabled = true`. Plan and
   apply with the API stopped, as above:

   ```sh
   terraform plan -var api_desired_count=0 -out staging.tfplan
   terraform apply staging.tfplan
   terraform output mailbox_secret_key_secret_name
   ```

2. Fill it with `openssl rand -base64 32`, keeping a copy in the
   operators' password manager:

   ```sh
   value=$(openssl rand -base64 32)
   aws secretsmanager put-secret-value --region ca-central-1 \
     --secret-id <name from the output> --secret-string "$value"
   ```

   It seals the mailboxes' passwords: a new value later means everyone
   connects their mailbox again.

3. Plan and apply again without `-var api_desired_count=0`. Settings ->
   Your email then offers to connect a mailbox.

## Turning on the web app's error reports

The API and the worker keep their own errors in the database (the admin
panel's Errors tab; decision 0080) with nothing to set. The web app's
server reports its errors to the API with a shared key, off until
Terraform's `error_reports_enabled` is true. As with Meta's secrets
above, the key needs a value before the API restarts with it.

1. Set `error_reports_enabled = true`, then plan and apply with
   `-var api_desired_count=0`, and read
   `terraform output error_report_key_secret_name`.
2. Put `openssl rand -base64 32` in it with
   `aws secretsmanager put-secret-value` (as above), and give the web
   app the same value as `ERROR_REPORT_KEY` where it runs (on Vercel,
   marked Sensitive; runbooks/zitadel-web-app.md).
3. Apply again without the override. **Check:** a request to
   `https://<staging host name>/v1/error-reports` without the key is a
   404, and a request with a key that is wrong is a 404 too. The web
   app's next server error shows in the admin panel's Errors tab as
   from the web app.

The key can be changed at any time: put a new value in both places and
restart both. Reports sent in between are refused, and nothing else.

## Turning on the web app

The web app runs on AWS beside the API, at its own host name (decision
0081): `app.staging.<base_domain>`. Its image is built and deployed by
the same workflow as the API.

1. In staging's Zitadel, the web application (runbooks/zitadel-web-app.md,
   section 1) with `https://app.staging.<base_domain>/api/auth/callback`
   as redirect URI, `/en` and `/fr` there as post-logout URIs, Refresh
   Token, token type JWT and development mode off. Note its client ID.
2. In `terraform.tfvars`:
   ```hcl
   web_url            = "https://app.staging.<base_domain>"
   web_oidc_client_id = "<client ID>"
   ```
   Plan and apply. The plan adds the web service, its target group, a
   certificate and DNS record for the host, a listener rule, and the
   secret `writ/staging/web/session-secret`; the API's `WEB_URL` changes
   (CORS and email links). The web service has no image yet, so its
   tasks fail to start until step 4: expect its alarm.
3. Put the cookie keys, without seeing them:
   ```sh
   aws secretsmanager put-secret-value --secret-id writ/staging/web/session-secret \
     --secret-string "$(openssl rand -base64 32)"
   ```
4. Deploy by hand: `gh workflow run deploy-staging.yml --ref main`. The
   run deploys the API (for `WEB_URL`), then builds and deploys the web
   app.

**Check:** `https://app.staging.<base_domain>/en` opens Writ's home page;
"Log in" goes to `auth.staging.<base_domain>`, signing in with a second
factor comes back to Today, and signing out returns to the home page.
The repository's Deployments list `staging-web` with the address.

### Serving the web app at the main domain

To serve the web app at `https://www.<base_domain>` when that domain's
DNS is outside Route 53 (Cloudflare for writhq.ca; decision 0083):

1. In Zitadel, add to the web application, beside the existing ones:
   redirect URI `https://www.<base_domain>/api/auth/callback` and
   post-logout URIs `https://www.<base_domain>/en` and `/fr`.
2. In `terraform.tfvars`:
   ```hcl
   web_url            = "https://www.<base_domain>"
   web_dns_external   = true
   web_redirect_hosts = ["app.staging.<base_domain>"]
   ```
   Plan and apply. The apply waits at the new certificate's validation.
3. While it waits, read the validation record:
   ```sh
   aws acm list-certificates --region ca-central-1 \
     --query "CertificateSummaryList[?DomainName=='www.<base_domain>'].CertificateArn" --output text
   aws acm describe-certificate --region ca-central-1 --certificate-arn <arn> \
     --query 'Certificate.DomainValidationOptions[0].ResourceRecord'
   ```
   and add it at the DNS provider as a CNAME, DNS only (not proxied).
   The apply goes on within minutes.
4. After the apply, point `www` at the load balancer: a CNAME to the
   value in `terraform output web` (`dns.traffic`), DNS only, replacing
   any record `www` had.
5. Deploy by hand, so the tasks get their new addresses:
   `gh workflow run deploy-staging.yml --ref main`.

**Check:** `https://www.<base_domain>/en` opens Writ; signing in comes
back to www; `https://app.staging.<base_domain>/en/app` answers 301 to
the same path on www.

## Applying a change

```sh
cd infra/environments/staging
terraform plan -out staging.tfplan
terraform apply staging.tfplan
```

Always apply a saved plan, so that what is applied is what was read.
Staging is always on (decision 0082), so any hour will do. If working
hours are ever turned back on, apply within them, or turn staging on
first (see "Working hours"): RDS refuses changes to a stopped instance,
and an apply at night sets the services' task counts back up while the
database is stopped.
`make infra-check` (also run by CI) checks formatting, validates and runs
the plan tests without AWS access; it is not a substitute for reading the
plan.

A change to a task's settings (CPU, memory, environment, secrets) reaches
running tasks at the next deploy. To apply it now, run the deploy workflow
by hand: `gh workflow run deploy-staging.yml --ref main`.

## Deploys

Merging to `main` with changes under `/api` or `/web` runs
`.github/workflows/deploy-staging.yml`: for `/api`, build, push, migrate
and deploy the API and the worker; for `/web`, build and deploy the web
app, after the API when both changed. A run by hand deploys both. Each
deploy shows in the repository's Deployments (`staging-api`,
`staging-web`) with its address and run. It
authenticates with OIDC; there are no AWS keys in GitHub. If the new tasks
do not become healthy, ECS returns to the previous version by itself and
the workflow fails.

Migrations run before the new version starts, while the old one is still
serving. Write them so that the previous version keeps working: add
first, remove in a later release.

The image is built for the CPU architecture the API's task definition
names (ARM64 in staging) and tagged `<commit>-arm64` (or `-amd64`). The
web image the same, from the web app's task definition, which also gives
the build the API's address (`NEXT_PUBLIC_API_URL`, written into the
browser's code). Staging is always on (decision 0082), so a merge
deploys at any hour. With working hours back on, a merge outside them
would fail at the migration, because the database is stopped, and
deploy nothing; the workflow would then be run again by hand:
`gh workflow run deploy-staging.yml --ref main`.

### Docker Hub log-in

The workflows that download images (CI, the sign-in checks, the deploys
and the Zitadel images) log in to Docker Hub first, with the
organisation secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` (a
read-only token): GitHub's runners share addresses, and Docker Hub
refuses downloads without a log-in once an address has used up its
limit ("429 Too Many Requests"). Without the secrets the step only says
so. The token expires; when jobs fail at "Log in to Docker Hub", make a
new read-only token and replace `DOCKERHUB_TOKEN`.

## Rolling back a deploy

**Preferred: revert the commit.** Revert it on `main` through a pull
request. The workflow deploys the previous code as a new image. This
keeps `main` and staging in agreement.

**Faster: point the service at the previous revision.** Each deploy is a
task definition revision; older ones remain.

```sh
aws ecs list-task-definitions --region ca-central-1 \
  --family-prefix writ-staging-api --sort DESC --max-items 5
aws ecs update-service --region ca-central-1 --cluster writ-staging \
  --service writ-staging-api --task-definition writ-staging-api:<revision>
aws ecs wait services-stable --region ca-central-1 --cluster writ-staging \
  --services writ-staging-api
```

Then revert the commit as well, or the next merge deploys the bad version
again.

**Migrations are not rolled back.** There is no "down" in deployed
environments. Either the previous version works with the new schema (the
rule above), or the fix is a new migration. Restoring the database to a
point in time creates a new instance and loses later writes; treat it as
a last resort and a deliberate decision.

## The daily purge

`purge retention` runs every night at 03:30 Toronto time as a one-off
task (decision 0021), as in production. (With `office_hours` it would
run on weekdays at 08:30 instead, while the database runs, and the
deadlines it enforces could slip by up to a weekend.) A run that exits with an error emails the alarms
topic, and so does the scheduler failing to start it. To run it now, use
the same network settings as the bootstrap command:

```sh
aws ecs run-task --region ca-central-1 --cluster writ-staging \
  --task-definition writ-staging-purge --launch-type FARGATE \
  --network-configuration "$(aws ecs describe-services --region ca-central-1 \
    --cluster writ-staging --services writ-staging-api \
    --query 'services[0].networkConfiguration' --output json)"
```

To pause it, set `purge_schedule_enabled = false` and apply.

`purge erase` deletes the tenant's import and export files from the files
bucket after the database. If it reports that deleting the files failed,
the person is erased all the same. Delete the files by hand, or the
lifecycle rules remove them within 45 days:

```sh
aws s3 rm --recursive --region ca-central-1 "s3://$(terraform output -raw files_bucket)/tenants/<tenant id>/imports/"
aws s3 rm --recursive --region ca-central-1 "s3://$(terraform output -raw files_bucket)/tenants/<tenant id>/exports/"
```

## Turning staging off and on

To stop paying for staging while nobody uses it (decision 0084), from
the repository root, with the AWS profile set:

```sh
make staging-off      # services to no tasks, databases stopped, alarms held
make staging-on       # databases first (5-10 minutes), then everything else
make staging-status
```

Off, everything at api, auth and app.staging is down, and deploys fail
(nothing changes). An apply turns the services back on; run
`make staging-off` again if staging should stay off. AWS starts a stopped
database by itself after seven days: `make staging-off` stops it again.
`make staging-on` right after `make staging-off` waits for a database
still stopping (a few more minutes), then starts it.

## Working hours

**Off since decision 0082: staging is always on.** The team works on it
at any hour and from more than one time zone, and a stop at a fixed
time was getting in the way. The rest of this section describes the
schedule as it works when turned back on: set `office_hours` in
`infra/environments/staging/main.tf` (its comment gives the values),
with `db_backup_window = "17:00-18:00"` and
`db_maintenance_window = "tue:18:30-tue:19:30"` so backups fall inside
the hours, and apply. The code is in
`infra/modules/environment/office_hours.tf`.

Turning it off: apply while the database is running (on a weekday
between 08:00 and 20:00 Toronto time, or after starting it by hand,
below). The schedules are deleted and the services are set to their
task counts; a database stopped at that moment would stay stopped
until started by hand.

With working hours on, staging runs on weekdays from 08:00 to 20:00
Toronto time and is off otherwise (issue #81). Each weekday:

| Time (Toronto) | What happens | By |
|---|---|---|
| 07:30 | the database starts | EventBridge Scheduler, `writ-staging-database-start` |
| 08:00 | the API, web and worker get their tasks back | Application Auto Scaling, `writ-staging-<service>-start` |
| 08:20 | alarms are unmuted; one still in ALARM is emailed now | alarm mute rules |
| 08:30 | the daily purge runs | `writ-staging-purge-retention` |
| 12:00 (13:00 in summer) | daily database backup | RDS backup window `17:00-18:00` UTC |
| Tuesday 13:30 (14:30 in summer) | database maintenance, if any | RDS maintenance window |
| 19:55 | the service and database alarms are muted | alarm mute rules |
| 20:00 | the services go to no tasks | Application Auto Scaling, `writ-staging-<service>-stop` |
| 20:15 | the database stops | EventBridge Scheduler, `writ-staging-database-stop` |

From Friday 20:00 to Monday 08:00 everything stays off. Redis (once
turned on), the load balancer, the firewall and the NAT instance stay on. Every schedule names
`America/Toronto`, so daylight saving time is followed. Statutory holidays
are not skipped.

**Alarms while off.** The alarms about the services and the database
(5xx rates, unhealthy or no healthy targets, worker not running, worker
errors, database CPU, memory and storage) are muted from 19:55 to 08:20,
and over the weekend. CloudWatch keeps evaluating them; only the emails
are held. When the window ends, an alarm whose state differs from its
state at 19:55 sends its email then: a morning start that failed is
reported at 08:20. The Redis alarm and the purge's alarms are never muted.
Muting covers every night, so while staging is turned on by hand at
night (below), its alarms stay quiet until 08:20.

**The database's seven days.** RDS starts a stopped instance by itself
after seven days. The weekday stop at 20:15 stops it again, so this
only matters if the schedules are disabled.

**Starting or stopping fails.** The database schedules retry for half an
hour. Stopping an instance that is already stopped, or starting one that
runs, fails harmlessly. Their failures are not alarmed (they have their
own schedule group, apart from the purge's alarm); if the services find no
database in the morning, the alarms at 08:20 say so. To check:

```sh
aws rds describe-db-instances --region ca-central-1 \
  --db-instance-identifier writ-staging --query 'DBInstances[0].DBInstanceStatus'
aws application-autoscaling describe-scaling-activities --region ca-central-1 \
  --service-namespace ecs --resource-id service/writ-staging/writ-staging-api --max-items 5
```

### Turning staging on by hand outside working hours

```sh
# 1. The database: several minutes, sometimes longer.
aws rds start-db-instance --region ca-central-1 --db-instance-identifier writ-staging
aws rds wait db-instance-available --region ca-central-1 --db-instance-identifier writ-staging

# 2. The services. The scheduled actions set each service's minimum and
#    maximum task count, so raise them, then the count itself.
#    Add web to the list once it is on.
for s in api worker; do
  aws application-autoscaling register-scalable-target --region ca-central-1 \
    --service-namespace ecs --scalable-dimension ecs:service:DesiredCount \
    --resource-id "service/writ-staging/writ-staging-$s" --min-capacity 1 --max-capacity 1
  aws ecs update-service --region ca-central-1 --cluster writ-staging \
    --service "writ-staging-$s" --desired-count 1 >/dev/null
done
aws ecs wait services-stable --region ca-central-1 --cluster writ-staging \
  --services writ-staging-api writ-staging-worker
curl https://<staging host name>/readyz
```

It goes off again at the next weekday's 20:00 and 20:15. On a weekend,
or to stop sooner, turn it off by hand:

```sh
for s in api worker; do
  aws application-autoscaling register-scalable-target --region ca-central-1 \
    --service-namespace ecs --scalable-dimension ecs:service:DesiredCount \
    --resource-id "service/writ-staging/writ-staging-$s" --min-capacity 0 --max-capacity 0
  aws ecs update-service --region ca-central-1 --cluster writ-staging \
    --service "writ-staging-$s" --desired-count 0 >/dev/null
done
aws ecs wait services-stable --region ca-central-1 --cluster writ-staging \
  --services writ-staging-api writ-staging-worker
aws rds stop-db-instance --region ca-central-1 --db-instance-identifier writ-staging
```

`office_hours = null` (as now) keeps staging on; the purge then runs at
03:30.

## The NAT instance

The private subnets reach the internet through one fck-nat instance
(`writ-staging-nat`, t4g.nano, in the first public subnet) instead of a
NAT gateway. Its security group accepts traffic only from the private
subnets; it has no SSH, key pair or instance role. Its Elastic IP is the
address the internet (Zitadel, SES, Meta) sees, as the gateway's was.

If its host fails, EC2's automatic recovery restarts it on healthy
hardware with the same address; outbound calls (sign-in checks, email,
Meta) fail for those few minutes. If it is stuck, replace it (below).

**Its image.** The image is pinned to one fck-nat release
(`nat_instance_ami_version` in `infra/modules/network`, now 1.4.0),
published by fck-nat's AWS account 568608671756. fck-nat re-publishes the
latest release's image every six months under a new date, and security
fixes arrive through `dnf` updates on the instance. A newer image does
not replace the running instance by itself (Terraform ignores the image
of a running instance). To move to the newest image of the pinned
release, or after raising the version, replace it in working hours,
when a few minutes without outbound traffic do not matter:

```sh
aws ec2 describe-images --region ca-central-1 --owners 568608671756 \
  --filters 'Name=name,Values=fck-nat-al2023-hvm-1.4.0-*-arm64-ebs' \
  --query 'sort_by(Images,&CreationDate)[-1].[ImageId,Name]'
cd infra/environments/staging
terraform plan -replace='module.staging.module.network.aws_instance.nat[0]' -out staging.tfplan
terraform apply staging.tfplan
```

## Cost

Estimated monthly cost of staging, in US dollars, with on-demand prices
for ca-central-1 as of late 2026 (rounded; check the AWS Pricing
Calculator before relying on them) and little traffic:

| | Always on, before #81 | With #81 |
|---|---|---|
| NAT | gateway and its address, about 43 | t4g.nano, its disk and address, about 8 |
| Load balancer (with its two public addresses) | about 25 | about 25 |
| WAF (web ACL, rules, requests) | about 12 | about 12 |
| RDS db.t4g.micro and 20 GB | about 17 | about 8 (instance about 280 hours a month; storage always billed) |
| Redis cache.t4g.micro | about 13 | none until the pilot (about 13 once on) |
| API and worker, 0.25 vCPU and 0.5 GB each | about 20 (x86, always on) | about 4 (Graviton, about 260 hours; worker on Spot) |
| Secrets, logs, alarms, ECR, S3, DNS | about 10 | about 10 |
| **Total** | **about 140** | **about 67** (about 80 with Redis) |

Staging's own Zitadel (decision 0033) adds its database and task, about
19 more at these hours (that decision, "Costs").

Redis is off (`redis_enabled = false`) while only the team uses staging:
the API then has no rate limits, as without `REDIS_URL`. Turn it on
before the pilot's first office signs in (docs/runbooks/pilot.md, step
1). The budget warns at 20, 40 and 60 USD a month, so anything left
running by mistake shows early.

The load balancer and WAF are now most of the bill. Without the
WAF (`waf_enabled = false`) it would be about 68; it stays, because
staging is where its rules are tuned before production. Web, when it is
turned on, adds about 2 a month at these hours.

## Load balancer access logs

Every request through the load balancer is logged to the access log
bucket, in gzip files under `alb/AWSLogs/<account id>/elasticloadbalancing/ca-central-1/<yyyy>/<mm>/<dd>/`,
every five minutes. **They are personal data**: each line has the
client's IP address and the full URL, query string included, so they
also hold unsubscribe tokens and, once, Meta's `hub.verify_token` (when
the webhook is first verified; change `META_VERIFY_TOKEN` afterwards if
that matters). Open them only to investigate an incident, with an
administrator role, and do not copy them out of ca-central-1. S3 deletes
them after 90 days (`alb_access_logs_retention_days`).

```sh
aws s3 cp --region ca-central-1 --recursive \
  "s3://$(terraform output -raw alb_access_logs_bucket)/alb/AWSLogs/<account id>/elasticloadbalancing/ca-central-1/2026/12/04/" ./alb-logs/
```

Delete the local copy when done. Before ever deleting the bucket, turn
access logs off first (AWS's advice: otherwise someone else's bucket of
the same name could receive them).

## The web application firewall

An AWS WAF web ACL in front of the load balancer (decision 0003, issue
#80): AWS's IP reputation list, known bad inputs, core and SQL injection
rule groups, a rate limit of 3,000 requests per address in five minutes
(`waf_rate_limit`), and two rules of ours that decide on large bodies and
missing User-Agents. `terraform output waf` shows its mode and log group.

**Staging starts in count mode** (`waf_mode = "count"`): nothing is
blocked, and every request a rule would have blocked is logged. Before
setting `waf_mode = "block"`, and again before production:

1. Use staging for real for a few days: sign in, import a CSV of a few
   thousand rows, write and send a long mailing (over 8 KB, in French
   too), open a signup form and confirm it, unsubscribe through a link
   and through Gmail's one-click button, accept an invitation, and let
   Meta deliver webhook messages (including one with `<b>` or `' OR` in
   its text).
2. Look for anything counted in the WAF log. The log keeps only requests
   a rule blocked or counted; the Authorization and Cookie headers and the
   query string are redacted.

   ```sh
   aws logs start-query --region ca-central-1 --log-group-name aws-waf-logs-writ-staging \
     --start-time $(date -v-7d +%s) --end-time $(date +%s) \
     --query-string 'fields @timestamp, action, httpRequest.httpMethod, httpRequest.uri, terminatingRuleId
       | sort @timestamp desc | limit 200'
   aws logs get-query-results --region ca-central-1 --query-id <id from above>
   ```

   In count mode the request is allowed, so look in each record's
   `nonTerminatingMatchingRules` and `ruleGroupList` for the rule that
   matched. The WAF console's "Logging insights" tab shows the same.
3. A legitimate request that would be blocked needs a change to
   `infra/modules/environment/waf.tf` (a narrower path in a pattern set,
   or one more rule of a group set to count), with a plan test, before
   blocking. Then set `waf_mode = "block"`, plan and apply.

If the firewall blocks something legitimate in block mode, the quickest
relief is `waf_mode = "count"` and apply (a minute or two); then fix the
rule. The CloudWatch metrics `AWS/WAFV2` (per rule, named
`writ-staging-<rule>`) show what each rule matched.

## Service alarms

Besides the worker and purge alarms, these email the alarms topic (and
again when they are over). The thresholds are variables of the
environment module.

| Alarm | Fires when | Look at |
|---|---|---|
| `writ-staging-target-5xx-rate` | more than 5% of requests in five minutes get a 5xx from the API (or web), in two of three periods, once there are 20 or more requests | the API's log group |
| `writ-staging-alb-5xx-rate` | the same, for 5xx from the load balancer itself (no healthy target, timeouts) | the access logs, the target groups |
| `writ-staging-api-unhealthy-targets` | an API task fails its health check (`/readyz`) for two of three minutes | the API's log group; the database |
| `writ-staging-api-no-healthy-targets` | no API task is healthy for three of five minutes, while one should be running | ECS service events |
| `writ-staging-db-cpu` | database CPU above 80% for 15 minutes | RDS Performance Insights, slow queries; `CPUCreditBalance` on a t4g instance |
| `writ-staging-db-free-storage` | less than 2 GB of database storage free | raise `db_allocated_storage_gb` and apply |
| `writ-staging-db-freeable-memory` | less than 100 MB of database memory free for 15 minutes | connections, instance class |
| `writ-staging-redis-memory` | Redis above 80% of its memory for 15 minutes | key count; rate limit keys should expire |

With web on, `writ-staging-web-unhealthy-targets` and
`writ-staging-web-no-healthy-targets` are added.

With working hours on, all of these but the Redis alarm are muted
outside them (see "Working hours"); staging is always on now, so none
is muted.

## Email (SES)

Staging sends from `no-reply@mail.staging.writhq.ca` through the
configuration set `writ-staging`; bounces and complaints reach the worker
through the topic and queue `writ-staging-ses-events`. What was set up by
hand, and why, is in decisions/0028 ("Staging as set up").

The account left the SES sandbox on 2026-12-15, so staging emails real
people: test with the mailbox simulator's addresses or your own, never
made-up addresses at real domains (they bounce and count against the
account). If the worker's jobs log `SES said AccessDeniedException`,
check that the account is still out of the sandbox
(`aws sesv2 get-account --region ca-central-1` shows
`ProductionAccessEnabled`): in it, even verified addresses are refused
(decisions/0028, step 8).

| Alarm | Fires when | Look at |
|---|---|---|
| `writ-staging-ses-bounce-rate` | the account's bounce rate is above 2% | the configuration set's events; which mailing |
| `writ-staging-ses-complaint-rate` | the complaint rate is above 0.05% | the mailing's audience and consent |
| `writ-staging-ses-events-dlq` | an SES event could not be handled | the worker's log group |

### Workspaces' sending domains

Workspaces may send from their own domains (decision 0091) once
`mail.workspace_domains` is true in `terraform.tfvars`. Before turning it
on, in each environment that shares the AWS account (staging and
production share one):

1. Tag Writ's own identities so no environment's worker can tag them:

   ```bash
   aws sesv2 tag-resource --region ca-central-1 \
     --resource-arn arn:aws:ses:ca-central-1:<account>:identity/mail.staging.writhq.ca \
     --tags Key=writ-environment,Value=platform
   ```

   and the same for `mail.writhq.ca`, and any other identity in the
   account (`aws sesv2 list-email-identities --region ca-central-1`).
   The worker may tag only identities with no `writ-environment` tag.
2. Set `workspace_domains = true` in `mail`, run `terraform plan`, check
   it adds `SENDING_DOMAINS` to the API and the worker and the
   `MakeWorkspaceIdentities` and `WorkWorkspaceIdentities` statements,
   and apply.
3. Check with a domain you control: add it in Email -> Sending domain,
   add its records, see it verified within 15 minutes of DNS showing
   them, send a test mailing and check its From and that it passes DKIM
   and DMARC, remove one DKIM record and see it broken (and the owners
   and admins told), put it back, then remove the domain and see the
   identity gone (`aws sesv2 get-email-identity` says NotFound).

## Rotating the Redis password

Raise `redis_credentials_version` by one, plan and apply: the new
password is set on Redis and written to `writ/staging/redis/url` in the
same apply. Then run the deploy workflow by hand so that new API tasks
read it. Until they do, rate limiting fails open (requests go ahead).
Do the same if the replication group is ever replaced.

## Rotating the database passwords

1. Raise `db_credentials_version` by one in the staging module call, then
   plan and apply. New passwords are written to Secrets Manager.
2. Run the role bootstrap task again (step 5). It sets the new passwords
   on the roles. Until the next step, running API tasks keep their open
   connections but new connections fail.
3. Run the deploy workflow by hand so that new tasks start with the new
   secret.

The RDS admin password is rotated by RDS itself.

## Budget alerts

Emails go to `budget_alert_emails` when the month's actual spend passes
50, 100 and 150 USD. The budget covers the whole AWS account.
