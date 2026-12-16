# Production

Production runs beside staging in the same AWS account (decision 0085),
from infra/environments/production, and changes only when a person
releases a commit staging already ran. Most steps are staging's
(docs/runbooks/staging.md) with `production` for `staging`; this page
gives the order and what differs. Steps 1 and 2 are done (2026-12-15),
and production's SES sending domain is set up (decisions/0028,
"Production as set up"); nothing else has run.

| | |
|---|---|
| API | https://api.writhq.ca |
| Sign-in (Zitadel) | https://auth.writhq.ca |
| Web app | https://www.writhq.ca (writhq.ca sends visitors there) |
| Cluster, names | `writ-production`, `writ-production-*` |
| State | `production/terraform.tfstate` in staging's state bucket |
| Releases | Actions → "Release to production", approved in the environment `production` |

## First-time setup, in order

### 1. Move writhq.ca's DNS to Route 53

Production's hosts are in writhq.ca itself, so Terraform needs its zone.
Today writhq.ca's nameservers are at Cloudflare.

1. Create the hosted zone `writhq.ca` in Route 53.
2. Copy every record from the current DNS into it before anything else:
   the MX and SPF records for email (privateemail.com), the apex and
   `www` records (the current site), and the `NS` records that delegate
   `staging.writhq.ca` to its own zone (otherwise staging stops
   resolving). Compare with `dig writhq.ca any` and the provider's list.
   While staging serves www, the bare writhq.ca is sent there by
   staging's load balancer, not Cloudflare's redirect rule: set
   `web_redirect_hosts_external = ["writhq.ca"]` in staging's tfvars,
   add the certificate record from output `web.redirect_dns` in both
   Cloudflare and the new zone, apply, then make the apex an alias (A)
   to staging's load balancer in the new zone.
3. At the registrar, set the domain's nameservers to the four the new
   zone lists. Wait until `dig NS writhq.ca` returns them, and check
   email and staging still work.

### 2. Count each environment's own spend

In the Billing console, Cost allocation tags, activate the user tag
`environment`. Production's budget only counts spend with
`environment = production`; until the tag is active it sees nothing and
never alerts. Activation takes up to a day. Done 2026-12-15. While the
account has credits, the budget counts spend after them, so it stays
near zero until they run out.

### 3. Configure production

```sh
cd infra/environments/production
cp backend.hcl.example backend.hcl          # the same bucket as staging
cp terraform.tfvars.example terraform.tfvars
terraform init -backend-config=backend.hcl
```

In `terraform.tfvars`, set `route53_zone_id` to the writhq.ca zone and
leave `api_desired_count` and `zitadel_desired_count` at 0. Leave
`web_url` unset for now: the apex and `www` still serve staging. Give
`oidc_audience` the placeholder `"pending"` (the Writ project does not
exist yet) and `zitadel_mail_from = "no-reply@mail.writhq.ca"`: Zitadel's
default sender, `no-reply@writhq.ca`, is not on a domain verified in SES.

`mail` and `own_sign_in_enabled` wait for step 6: both need `web_url`
(every email links to the unsubscribe page, and sign-ins finish at the
web app's callback), and the plan refuses them without it.

### 4. First apply

```sh
terraform plan -out production.tfplan
terraform apply production.tfplan
```

Read the plan first. Everything it creates should be new: nothing named
`staging` changes. On 2026-12-15 it was 212 to add, 0 to change, 0 to
destroy, with `api.` and `auth.writhq.ca` and two certificate records as
its only DNS. Then confirm the alarm subscriptions AWS emails.

Then the SES alarms, by hand like the rest of SES, on the topic the
apply made. The rates are per configuration set, so staging's and
production's alarms each watch their own:

```sh
TOPIC=$(terraform output -raw alarms_topic_arn)  # or arn:aws:sns:ca-central-1:<account>:writ-production-alarms
for m in BounceRate:0.02 ComplaintRate:0.0005; do
  aws cloudwatch put-metric-alarm --region ca-central-1 \
    --alarm-name "writ-production-ses-$(echo ${m%%:*} | sed 's/Rate//' | tr A-Z a-z)-rate" \
    --namespace AWS/SES --metric-name "Reputation.${m%%:*}" \
    --dimensions Name=ses:configuration-set,Value=writ-production \
    --statistic Maximum --period 3600 --evaluation-periods 1 --threshold "${m#*:}" \
    --comparison-operator GreaterThanThreshold --treat-missing-data notBreaching \
    --alarm-actions "$TOPIC" --ok-actions "$TOPIC" --tags Key=environment,Value=production
done
aws cloudwatch put-metric-alarm --region ca-central-1 --alarm-name writ-production-ses-events-dlq \
  --namespace AWS/SQS --metric-name ApproximateNumberOfMessagesVisible \
  --dimensions Name=QueueName,Value=writ-production-ses-events-dlq \
  --statistic Maximum --period 300 --evaluation-periods 1 --threshold 0 \
  --comparison-operator GreaterThanThreshold --treat-missing-data notBreaching \
  --alarm-actions "$TOPIC" --tags Key=environment,Value=production
```

### 5. Zitadel, the database roles and the secrets

As for staging:

- Zitadel: docs/runbooks/zitadel.md (masterkey, images, setup, first
  admin). Then set `zitadel_desired_count = 1`, apply, and make the Writ
  project and the web application (docs/runbooks/zitadel-web-app.md, with
  `https://www.writhq.ca`). Put their IDs in `oidc_audience` and
  `web_oidc_client_id`. Production's Zitadel has its own users; nobody's
  staging account carries over.
- Database roles: staging's runbook, step 5, with production's
  `bootstrap_roles_command` and cluster `writ-production`.
- The erasure key (step 5b) and the web app's session secret ("Turning
  on the web app"). Use new values made for production; never reuse
  staging's.
- Zitadel's own email: docs/runbooks/zitadel.md, section 7, with an IAM
  user `writ-production-zitadel-smtp` allowed only
  `no-reply@mail.writhq.ca`. Without it Zitadel cannot send its
  verification or reset messages (Writ's own sign-in pages send theirs
  through the worker).
- Writ's own sign-in pages: the machine user `writ-signin` and its
  token in `writ/production/app/signin-zitadel-token`, as
  docs/runbooks/zitadel.md says (the item on decision 0069). The
  secret exists once `own_sign_in_enabled` is applied at step 6; put
  the token in before the API starts again.

### 6. Turn on the web app at www

This is when writhq.ca moves from the current site to Writ. In Route 53,
delete the apex and `www` records copied in step 1; Terraform makes its
own and cannot replace them. In staging, take `writhq.ca` out of
`web_redirect_hosts_external` and `www.writhq.ca` out of `web_url`, and
apply, so staging stops answering for them. Then set:

```hcl
web_url            = "https://www.writhq.ca"
web_redirect_hosts = ["writhq.ca"]

mail = { ... }  # the writ-production values, from decisions/0028
own_sign_in_enabled   = true
signin_passkey_domain = "writhq.ca"
```

and apply. With own sign-in, the API also requires a second step itself
and asks Zitadel about each token (decision 0069), so its two
introspection secrets must be filled before the API starts with them, as
on staging (2026-12-16):

1. In Zitadel's console, Projects -> Writ -> New: `Writ API`, type API,
   authentication Basic. Do it before anyone signs in: earlier tokens do
   not name it, and their holders must sign in again.
2. Plan and apply only the two secrets first:
   `-target='module.production.aws_secretsmanager_secret.signin["introspection-client-id"]'`
   and the same for `introspection-client-secret`.
3. Put the client ID and secret in them. The secret is shown once; pipe
   it in (never into chat or a file). A made-up token posted to
   `<issuer>/oauth/v2/introspect` with them answers `{"active":false}`
   when they are right.
4. Then the full plan and apply. Not while a release is running: a
   release builds on the newest task definition it sees, and one that
   started before the apply keeps the old settings (release again if
   so). The API's start log then shows `token_introspection` and
   `mfa_required` true.

Put the sign-in token (step 5) in its secret and release
again, then switch the web application to Writ's pages in Zitadel's
console (docs/runbooks/zitadel-web-app.md, "Writ's own sign-in pages":
Login V2 with base URI `https://www.writhq.ca`, and the instance's
"Login V2 required" off). The site is down from deleting those records until the apply
finishes (a few minutes).

### 7. The GitHub environment

```sh
gh api -X PUT repos/Writ-HQ/writ/environments/production --input - <<'EOF'
{
  "reviewers": [{"type": "User", "id": <your GitHub user id>}],
  "deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}
}
EOF
gh api -X POST repos/Writ-HQ/writ/environments/production/deployment-branch-policies -f name=main -f type=branch
gh variable set AWS_DEPLOY_ROLE_ARN --env production --body "$(terraform output -raw github_deploy_role_arn)"
gh variable set RELEASE_ENABLED --env production --body true
```

The reviewers approve every release; add the team's other operators the
same way (`gh api users/<login> --jq .id` gives an id). Releases run only
from main.

### 8. First release, then start everything

1. Actions → "Release to production" → Run workflow (leave the commit
   empty for what staging runs now), then approve it when it waits.
2. Set `api_desired_count = 1` and apply: the API, worker and purge
   start.
3. Release once more, so that the worker and purge carry the image.
4. Check https://api.writhq.ca/readyz and sign in at
   https://www.writhq.ca.
5. Make the operators platform admins: as `writ_owner`, acting for each
   user, as decisions/0005 says (the SQL is in migration 00010); a
   trigger records it as a security event. They sign in once first, so
   their user exists. Then load the riding data
   (docs/before-launch.md, the geodata and basemap items).

## Releasing

Merge to main as usual; staging deploys it. When staging looks right:

```sh
gh workflow run release-production.yml --ref main                  # what staging runs now
gh workflow run release-production.yml --ref main -f commit=<sha>  # a particular commit
gh workflow run release-production.yml --ref main -f summary="..." # with a line for the notes
```

The run waits for approval (Actions, or the repository's Deployments
page). After approval it builds both images, migrates, and rolls out the
API, the worker and then the web app. A failed build changes nothing; a
failed migration releases nothing.

### Releases on GitHub

Each successful release is published on the repository's Releases page,
tagged `v<year>.<month>.<day>` on Toronto's clock (`.2`, `.3` for later
ones the same day). Its notes start with the summary given, if any, then
list the pull requests merged since the previous release, with
dependency updates apart; `@` names in titles are put in code, so the
notes notify nobody. Releasing the same commit again (step 8.3) publishes
nothing. The release can be edited on GitHub afterwards; the tag should
not be moved. If the repository's rules restrict who may create tags,
allow GitHub Actions to create `v*` tags.

## Rolling back

Release the previous commit: run the workflow with its SHA (it reuses
the images already built for it). Migrations are not rolled back, as in
staging; the old version must work with the new schema. Its GitHub
release says it returns production to an earlier commit.

## Growing

When more than the pilot uses Writ, set `high_availability = true` and
apply: two tasks of the API, web app and Zitadel, a NAT gateway per
zone, and databases in two zones (each switch takes a few minutes of
database failover). It roughly doubles the bill.
