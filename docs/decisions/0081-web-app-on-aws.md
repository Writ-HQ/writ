# 0081: The web app on AWS, beside the API

Date: 2026-12-14

## Why

The runbooks expected the web app on Vercel. Before anything was set up
there, the team chose to run it on AWS instead:

- **Data stays in Canada.** The web app's server renders pages with
  people's data and holds the sign-in cookie; on AWS it runs in
  ca-central-1 like the rest of Writ.
- **Cost.** Vercel's free plan does not allow commercial use; its paid
  plan is per team member. One small Fargate task in working hours costs
  a few dollars a month.
- **One place.** The same account, load balancer, firewall, alarms and
  deploy workflow as the API.

What is given up: a preview address for every pull request.

## Decision

- **A Docker image of the web app** (`web/Dockerfile`): Next.js's
  standalone server on Node 24 Alpine, run as the `node` user. The build
  runs on the builder's own CPU and fetches sharp's binary for the
  target's (ARM64 in staging), so no emulation is needed.
  `NEXT_OUTPUT=standalone` turns the standalone output on only there;
  local builds and Vercel are unchanged.
- **Its own host on the load balancer** (`infra/modules/environment/web.tf`):
  with `web_url` on another host than the API's, that host gets its own
  certificate (SNI), DNS record and a host rule to the web service;
  every other host stays the API's. With `web_url` on the API's host,
  the older layout stays (web by default, `/v1/*` to the API). Staging
  turns the web app on when `web_url` is set.
- **Its settings from Terraform:** `APP_URL`, `API_URL`,
  `NEXT_PUBLIC_API_URL`, `OIDC_ISSUER` (the environment's Zitadel),
  `OIDC_CLIENT_ID` (`web_oidc_client_id`) and `ENVIRONMENT`.
  `SESSION_SECRET` is a Secrets Manager secret a person fills once, so
  no copy is in a plan or the state.
- **Deployed by the same workflow.** A push deploys what it changed
  (`api/`, `web/`), the API first; a run by hand deploys both. The web
  build takes the API's address from the web app's task definition, so
  the image and Terraform agree.
  (2026-12-17: "what it changed" is now each part's changes since
  staging last deployed it successfully, from GitHub's Deployments, not
  since the push's previous commit. Deploys that failed while staging
  was off had left the web app's changes from #281 to #289 behind.)
- **Deploys show in GitHub's Deployments** (`staging-api`,
  `staging-web`), recorded through the REST API. A job `environment`
  would change the OIDC subject GitHub presents
  (`...:environment:staging` instead of `...:ref:refs/heads/main`), which
  the deploy role refuses by design.

## Not yet

- The web app's `/` health check goes through next-intl's redirect
  (a 307), which the target group accepts; a dedicated health route
  would be clearer.
- The firewall counts (staging) and does not block: its managed body
  rules may catch server actions with large bodies (imports, pictures).
  Check its log before it blocks.
- `ABUSE_EMAIL` and the browser's Sentry DSN are build arguments the
  workflow does not pass yet.
