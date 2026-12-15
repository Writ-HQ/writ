# Production

Production runs beside staging in the same AWS account (decision 0085),
from infra/environments/production, and changes only when a person
releases a commit staging already ran. Most steps are staging's
(docs/runbooks/staging.md) with `production` for `staging`; this page
gives the order and what differs. Nothing here has run yet.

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
never alerts. Activation takes up to a day.

### 3. Configure production

```sh
cd infra/environments/production
cp backend.hcl.example backend.hcl          # the same bucket as staging
cp terraform.tfvars.example terraform.tfvars
terraform init -backend-config=backend.hcl
```

In `terraform.tfvars`, set `route53_zone_id` to the writhq.ca zone and
leave `api_desired_count` and `zitadel_desired_count` at 0. Leave
`web_url` unset for now: the apex and `www` still serve the current site.

### 4. First apply

```sh
terraform plan -out production.tfplan
terraform apply production.tfplan
```

Read the plan first. Everything it creates should be new: nothing named
`staging` changes. Then confirm the alarm subscriptions AWS emails.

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

### 6. Turn on the web app at www

This is when writhq.ca moves from the current site to Writ. In Route 53,
delete the apex and `www` records copied in step 1; Terraform makes its
own and cannot replace them. In staging, take `writhq.ca` out of
`web_redirect_hosts_external` and `www.writhq.ca` out of `web_url`, and
apply, so staging stops answering for them. Then set:

```hcl
web_url            = "https://www.writhq.ca"
web_redirect_hosts = ["writhq.ca"]
```

and apply. The site is down from deleting those records until the apply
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
