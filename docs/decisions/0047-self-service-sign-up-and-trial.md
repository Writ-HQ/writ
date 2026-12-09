# 0047: Anyone can sign up, with a 14-day free trial

Date: 2026-12-09

## Decision

- **Anyone can sign up and create a workspace on their own,** of every
  kind, constituency offices and campaigns included. Writ does not check
  who they are before they start. Today only platform admins create
  workspaces (decision 0005); `TENANT_SELF_SERVE` becomes the normal way.
- **Every new workspace gets a 14-day free trial.**

How sign-up, the setup questions and the trial work is a proposal, not
yet approved: docs/proposals/onboarding.md. Nothing is built yet.

## What follows

- **Safeguards replace checking people first:** verified email and MFA,
  limits on how many workspaces one person creates, and limits on
  sending during the trial (the proposal lists them).
- **Free trials for campaigns need an election lawyer's view** before
  they are offered. A service given free can count as a political
  contribution (docs/product-plan.md, Guardrails, 6). The trial is the
  same published offer for every customer, which may be enough; the
  lawyer decides. Tracked in docs/before-launch.md.
- **Writ needs billing** for a trial to end in a paid plan. There is
  none yet.
- **Zitadel's "Register allowed"** is turned on when self-service
  launches (docs/runbooks/zitadel-web-app.md, step 2).
