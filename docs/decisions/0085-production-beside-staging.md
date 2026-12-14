# 0085: Production beside staging, released by approval

Date: 2026-12-14

## Why

Staging (decision 0003) is where the team tries changes; nobody outside
it should depend on it, and staging is turned off when unused (decision
0084). Pilot offices need an environment that is always on, holds real
data, and changes only when someone decides to release.

## Decision

- **Same AWS account as staging** (the team's choice): one bill, one
  set of credits. Every resource name carries `production`; its network
  is 10.30.0.0/16 (staging's is 10.20.0.0/16); its state is
  `production/terraform.tfstate` in the same bucket. The account's one
  GitHub OIDC provider is staging's; production reuses it.
- **infra/environments/production** uses the same module as staging.
  It starts at pilot size: one task of the API, worker, web app and
  Zitadel; one NAT gateway; single-zone databases (the API's on a
  db.t4g.small); 30-day backups; logs kept 90 days; Redis rate limiting
  on; the firewall blocking. `high_availability = true` grows it to two
  tasks, a NAT gateway per zone and multi-zone databases without a
  rebuild. x86 tasks and an on-demand worker until staging's Graviton
  and Spot have run for a few weeks.
- **Hosts:** api.writhq.ca, auth.writhq.ca (its own Zitadel, its own
  users) and www.writhq.ca, with the bare writhq.ca sent to www. They
  need writhq.ca's DNS in Route 53 (docs/runbooks/production.md, step 1).
- **Releases** (.github/workflows/release-production.yml) are run by
  hand. They take a commit that staging deployed successfully and that
  is on main (by default the newest such commit). They wait in the
  GitHub environment `production` for a required reviewer to approve,
  then build the images from that commit and migrate. Last they roll
  out the API, the worker and the web app. The images are rebuilt
  because the web image carries its API's address.
- **Only jobs in the environment `production` can deploy:** the deploy
  role trusts the subject `environment:production` and nothing else (the
  github-deploy module's `github_environment`). A push to main can never
  reach production.
- **Budget:** production's counts only its own spend (150, 250 and 350
  USD), through the `environment` cost allocation tag.

## Consequences

- Staging and production share account-wide limits and the account's
  root access; a separate account would isolate them better, and moving
  later means rebuilding production in the new account.
- Until writhq.ca's DNS is in Route 53, production cannot be applied.
- Staging's budget still counts the whole account, production included.
- A release rebuilds images, so it takes about as long as a staging
  deploy. What production runs is what staging ran, built again from the
  same commit.
