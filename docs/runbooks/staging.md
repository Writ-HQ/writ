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
| Worker service and task family | `writ-staging-worker` |
| Daily purge task family and schedule | `writ-staging-purge`, schedule `writ-staging-purge-retention` in group `writ-staging` (03:30 Toronto time) |
| Redis | ElastiCache replication group `writ-staging-redis` (Valkey, one node) |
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
cp terraform.tfvars.example terraform.tfvars  # domain, alert email, Zitadel issuer and audience
terraform init -backend-config=backend.hcl
```

Neither file is committed. Set `route53_zone_id` if the domain's DNS is in
Route 53; leave it out to add DNS records by hand.

### 3. Pin the PostgreSQL version

`main.tf` asks for `"18"`, which lets RDS choose the minor version. Find
the latest and pin it there before the first apply:

```sh
aws rds describe-db-engine-versions --engine postgres --region ca-central-1 \
  --query 'DBEngineVersions[?starts_with(EngineVersion, `18`)].EngineVersion' --output text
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

## Applying a change

```sh
cd infra/environments/staging
terraform plan -out staging.tfplan
terraform apply staging.tfplan
```

Always apply a saved plan, so that what is applied is what was read.
`make infra-check` (also run by CI) checks formatting, validates and runs
the plan tests without AWS access; it is not a substitute for reading the
plan.

A change to a task's settings (CPU, memory, environment, secrets) reaches
running tasks at the next deploy. To apply it now, run the deploy workflow
by hand: `gh workflow run deploy-staging.yml --ref main`.

## Deploys

Merging to `main` with changes under `/api` runs
`.github/workflows/deploy-staging.yml`: build, push, migrate, deploy. It
authenticates with OIDC; there are no AWS keys in GitHub. If the new tasks
do not become healthy, ECS returns to the previous version by itself and
the workflow fails.

Migrations run before the new version starts, while the old one is still
serving. Write them so that the previous version keeps working: add
first, remove in a later release.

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
task (decision 0021). A run that exits with an error emails the alarms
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
