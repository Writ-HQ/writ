# Pilot readiness: from bare AWS to a working pilot

Issue #124. One order for the steps that put what is built in front of
the pilot office, on staging. Each step links to the document that has
the detail, names the settings it needs, and ends with a check and the
item in docs/before-launch.md to tick (with the date) once the check
passes.

Nothing here is done by Claude or by CI: a person runs every step, with
their own access to AWS, DNS, Zitadel, Vercel and Meta. Never run
`terraform apply` without reading the plan first.

Write down what you see as you go: a value that differs from these
documents is a finding, not something to work around. Fix the document
or the code, then carry on.

## 0. Before you start

- [ ] An AWS account for staging, with an operator who can create IAM
      roles. The region is always `ca-central-1`.
- [ ] A base domain whose DNS you control (Route 53 or elsewhere), and
      names for: the API (`api.staging.<base>`), Zitadel
      (`auth.staging.<base>`), the web app (Vercel's, or
      `app.staging.<base>`), sending mail (`mail.staging.<base>`) and
      forwarded mail (`cases.staging.<base>`, say).
- [ ] A shared password manager for the operators: several keys below
      are kept there and nowhere else.
- [ ] `terraform`, the AWS CLI, `gh` and `openssl` on the operator's
      machine. `make infra-check` passes on `main`.

## 1. Staging infrastructure and Zitadel

**Do:** docs/runbooks/staging.md, "First-time setup", steps 1–7. Its
step 2 sends you to docs/runbooks/zitadel.md, sections 1–6, for
staging's own Zitadel (decision 0033): the masterkey, the images, the
first start, the break-glass user, the Writ project and its
applications, Force MFA, token lifetimes. `oidc_audience` is a
placeholder until the project exists; set it then and apply again.

**Settings:** `terraform.tfvars` (domains, `base_domain`,
`oidc_audience`, `budget_alert_emails`), `ERASURE_KEY` (step 5b),
`AWS_DEPLOY_ROLE_ARN` and `DEPLOY_ENABLED` (step 6).

**Check:**
- `curl https://api.staging.<base>/readyz` answers 200.
- Every alarm address has confirmed its subscription.
- The purge ran once (staging.md, step 7).
- The token test in docs/runbooks/zitadel-smoke-test.md passes against
  staging's Zitadel. Write down the access token's claims, as it asks.

**Before the office signs in:** staging starts without Redis, to save
money while only the team uses it, so the API has no rate limits. Set
`redis_enabled = true` in infra/environments/staging/main.tf, plan and
apply, then check that the API logs no Redis errors.

**Tick:** "The staging infrastructure has been applied and a deploy has
run", "`ERASURE_KEY` is provisioned" (staging), "`purge retention` runs
daily", "Redis runs in staging", "The worker runs in staging", "Zitadel
is self-hosted in AWS ca-central-1" (staging), and after a day of use,
"Staging's working hours have run against real AWS".

## 2. Email through SES

**Do:** decision 0028, "Setting up SES for staging", steps 1–11: domain
identity with DKIM, MAIL FROM, DMARC, the events topic and queue, the
configuration set, the sandbox, alarms, then Terraform's `mail`. Ask for
production access now: AWS's answer can take days.

Then docs/runbooks/zitadel.md, section 7, so that Zitadel's own emails
(verification, password resets) go through SES too.

**Settings:** Terraform's `mail` (`from`, `identity`,
`configuration_set`, the events topic and queue) and `web_url`, which
mail requires.

**Check:** a test mailing in a staging workspace, to the SES mailbox
simulator (decision 0028, step 11). The bounce suppresses the address,
the complaint opts the person out, the delivery is counted. An
invitation arrives in a real inbox in both languages. Zitadel's
verification email arrives.

**Tick:** "Email goes through Amazon SES in ca-central-1", "SES's
bounces and complaints reach Writ". Once AWS grants it, note that
production access was granted.

## 3. The web app

**Do:** docs/runbooks/zitadel-web-app.md, sections 1–5: the web
application in Zitadel, the instance settings (Register allowed stays
**off**), Vercel's environment variables, the end-to-end check. Keep
"Opening sign-up" for later: it waits on billing (#123).

**Settings:** on AWS (decision 0081), Terraform's `web_url` and
`web_oidc_client_id`, and the session secret (runbooks/staging.md,
"Turning on the web app"); on Vercel instead, `APP_URL`,
`NEXT_PUBLIC_API_URL`, the OIDC settings and `SESSION_SECRET` (that
runbook's table). Set `ABUSE_EMAIL` once Writ has an address someone reads.
In Terraform, `web_url` is the web app's origin, so the API allows it
(CORS).

**Check:** that runbook's section 4. Sign in with MFA, see Today, sign
out. A public signup form opens from another browser and its
confirmation email arrives.

**Tick:** "Web sign-in has run end to end against Zitadel", "The public
pages can reach the API".

## 4. Passkeys

**Do:** in staging's Zitadel, allow passkeys (zitadel-web-app.md,
"Opening sign-up", the passkey item: this one does not wait for
sign-up).

On the local Zitadel (same version), a passkey alone satisfied Force
MFA and a password alone was asked for a second factor (decision 0004,
2026-12-11; `infra/zitadel/local/passkey-check.py`). Staging confirms it
with a real device.

**Check:** sign in with a passkey only. **Write down whether Force MFA
accepted the passkey alone or asked for a second factor.** Read it from
what Zitadel did, not from its documentation. Then repeat the token test
(zitadel-smoke-test.md) and note the authentication-method claim, if
any. before-launch.md's first item needs it.

## 5. Documents and forwarded email

**Do:**
- **The malware scan** is in Terraform (decision 0036) and starts with
  the first apply. Nothing to set up.
- **Forwarded email** (decision 0037; before-launch.md, "Forwarded email
  is received on staging"):
  - verify the receiving domain in SES;
  - point its MX record at `inbound-smtp.ca-central-1.amazonaws.com`;
  - set Terraform's `inbound`, and apply;
  - make the rule set active. An account has one active set per
    region, and Terraform doesn't take it over.

**Check:**
- The scan checks in before-launch.md's item for it: a clean PDF and
  a phone photo open once clean; the EICAR test file (renamed .pdf, with
  a `%PDF-` first line, as the upload accepts only real documents) comes
  back infected, is deleted and is audited.
- Forward an email with `[Case #1]` in the subject from a member's
  verified address: it is filed on that case with its attachment.
- Forward one from an address that isn't a member's: it is refused, and
  the refusal is in the activity log.

**Tick:** "Documents on cases are scanned for malware on staging",
"Forwarded email is received on staging". Ask the pilot office to try
forwarding from its own mail program (the item after it).

## 6. Meta: the inbox and posts

**Do:**
1. Make Writ's Meta app and try it with your own Page first:
   docs/runbooks/meta-facebook-test.md (it runs against a local API,
   which is faster for finding problems).
2. Turn Meta on for staging: docs/runbooks/staging.md, "Turning on Meta
   and webhooks". Set Terraform's `meta`, fill the three secrets, set
   `META_APP_ID` in Vercel (the same id), and point the app's webhook at
   `https://api.staging.<base>/v1/webhooks/meta`.
3. Submit App Review for every permission in decisions 0029, 0034 and
   0035 (before-launch.md, "Writ's Meta app is real"). Review takes
   weeks. Until it passes, only people with a role on the app can
   connect a Page.

**Check:** meta-facebook-test.md, section 8, against staging: history
imported, a message arrives live, a reply arrives in Messenger, comments
arrive, a scheduled post publishes (with a picture, and on Instagram),
auto-replies send.

**Tick:** "The web app's Meta login is set up", "Writ's Meta app is
real" (once App Review passes), "Comments go through the real Graph
API", "Auto-replies run against real Meta", "Posts are published
through the real Graph API", "Posts with pictures are published through
the real Graph API".

## 7. Outgoing webhooks (when a pilot workspace wants them)

**Do:** docs/runbooks/staging.md, "Turning on Meta and webhooks", with
`webhooks_enabled`.

**Check:** add an endpoint (a request bin you control), add a person,
and check the delivery's signature as Standard Webhooks describes (decision 0059).

**Tick:** the "Webhooks: key and egress" note in before-launch.md.

## 8. Before the pilot office signs in

- [ ] Use staging yourself for a few days, then read the firewall's log
      and move it to `block` (staging.md, "The web application
      firewall"). Tick "Load balancer access logs, a web application
      firewall and…".
- [ ] Create the pilot office's workspace as a platform admin, invite
      its owner, then hand over ownership and leave it (before-launch.md,
      "Platform admins must hand over ownership…").
- [ ] **Book the penetration test** for week 15 (CLAUDE.md, roadmap).
      Give the testers staging, a workspace of fictional data, and this
      runbook. Everything under "Before the penetration test" in
      before-launch.md must be done first.

## Not part of the pilot

These stay off on staging until #123 is answered: payments
(`PAYMENTS_TOKEN_KEY`, Helcim), billing (`BILLING_*`, Helcim), trials (`TENANT_TRIALS`)
and self-service sign-up (`TENANT_SELF_SERVE`, Zitadel's
Register allowed). See before-launch.md.
