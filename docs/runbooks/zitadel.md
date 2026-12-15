# Zitadel: running Writ's own identity provider

How staging's (and later production's) Zitadel is put in place, started,
configured, upgraded, backed up and restored (decision 0033, issue #86).
Zitadel runs in AWS ca-central-1 beside the rest of the environment:
`infra/modules/environment/zitadel*.tf`.

- Staging: `https://auth.staging.<domain>`. Production:
  `https://auth.<domain>`. `<domain>` is the Terraform variable
  `base_domain` (staging) / `zitadel_base_domain` (module).
- One ECS service, `writ-<env>-zitadel`; each task runs Zitadel's API
  (port 8080) and the Login V2 UI (port 3000, under `/ui/v2/login`).
- Its own RDS instance, `writ-<env>-zitadel`, that only Zitadel's tasks
  can reach.
- Secrets under `writ/<env>/zitadel/` in Secrets Manager.
- Version and image digests: `infra/zitadel/release.json`, equal to
  Terraform's `zitadel_version` and `zitadel_image_digests` (a plan test
  checks). Writ's images are built from them by the workflow **Zitadel
  setup and upgrade** (`.github/workflows/zitadel.yml`).

For a local Zitadel on a laptop, see `zitadel-local.md`. To check sign-in
end to end, `zitadel-smoke-test.md` and `zitadel-web-app.md`.

Never run `terraform apply` from an agent or CI: a person applies, as for
the rest of staging (`staging.md`). Staging is off outside weekdays 08:00
to 20:00 Toronto time; Zitadel starts at 07:45 and stops at 20:00, its
database at 07:30 and 20:15. Do everything below in working hours.

## 1. Before the first apply (a person)

- [ ] **Choose the domain.** The host name becomes the issuer of every
      token and is fixed when setup first runs: changing it later means
      setup again and every token's `iss` changes. Set `base_domain` in
      `infra/environments/staging/terraform.tfvars`.
- [ ] **DNS.** With the zone in Route 53 (`route53_zone_id`, or
      `zitadel_route53_zone_id` if the auth host is in another zone),
      Terraform creates the certificate's validation record and the alias
      to the load balancer. Otherwise, after the apply starts, add the
      records in the output `zitadel.certificate_validation_records` by
      hand, and a CNAME from the auth host to `load_balancer_dns_name`.
      The apply waits at `aws_acm_certificate_validation.zitadel` until
      the certificate is issued.
- [ ] **The masterkey**, ready to put in right after the apply (step 2).
      Generate it on a trusted machine:
      `tr -dc A-Za-z0-9 </dev/urandom | head -c 32`. Store it in the
      operators' password manager, held by two people, apart from the
      database backups. Losing it loses the instance: every user would
      register and enrol a second factor again, with new subject
      identifiers. It is never in Terraform.
- [ ] **SES SMTP user** (section 7) can wait until after the first start,
      but email verification and password reset need it before anyone
      but the operators signs in.
- [ ] **`zitadel_desired_count = 0`** in `terraform.tfvars` for the first
      apply: no Zitadel task can start before the masterkey, the images
      and setup exist.
- [ ] **`oidc_audience` is required but not known yet**: the project is
      created in section 4. Give it a placeholder such as `"pending"` for
      the first apply; the API rejects every token until it is replaced.

## 2. First apply and first start

In order. Each `aws ecs run-task` command is in the output
`zitadel.run_task_commands`; it runs in the private subnets with
Zitadel's security group. Follow each task in its log group (output
`log_groups`) and check it stopped with exit code 0:

```sh
aws ecs describe-tasks --cluster writ-staging --tasks <task arn> \
  --query 'tasks[0].containers[].{name:name,exit:exitCode,reason:reason}'
```

1. [ ] **Apply** (a person), with `zitadel_desired_count = 0`.
2. [ ] **Put the masterkey** in its secret (output
       `zitadel.masterkey_secret_name`), from a file so it is not in the
       shell history, then delete the file:

       ```sh
       aws secretsmanager put-secret-value --region ca-central-1 \
         --secret-id writ/staging/zitadel/masterkey \
         --secret-string file://masterkey.txt
       ```

3. [ ] **Bootstrap the database**: `run_task_commands.bootstrap_db`.
       Creates the `zitadel` role with its password from
       `writ/staging/zitadel/role-password` and gives it the `zitadel`
       database (`infra/zitadel/initdb/01-zitadel-role.sh`).
4. [ ] **Create the schemas**: `run_task_commands.init` (`zitadel init
       zitadel`, as the `zitadel` role). It runs Writ's Zitadel image,
       which is not in ECR before the first setup: build and push it
       first as the workflow does (`infra/zitadel/Dockerfile`, both
       platforms, `ZITADEL_IMAGE=ghcr.io/zitadel/zitadel@<digest from
       release.json>`, tagged with the release's version), and copy the
       login image. The workflow then finds both and skips building.
5. [ ] **Build and set up**: in GitHub, Actions → **Zitadel setup and
       upgrade** → Run workflow, from `main`, with **first setup**
       ticked. Needs `DEPLOY_ENABLED` and `AWS_DEPLOY_ROLE_ARN`, as the
       deploy workflow does. It builds Writ's Zitadel image and copies the
       login image into ECR, then runs `zitadel setup`, which creates the
       instance, the first administrator and the login UI's machine user,
       whose token the second container of the task puts in
       `writ/staging/zitadel/login-client-pat`.
       - [ ] **confirm** the secret `login-client-pat` now has a value.
             If the copier could not write it, create the token by hand
             (Zitadel's console → the `login-client` user → Personal
             access tokens), put it in the secret, and note it here.
6. [ ] **Start the service**: set `zitadel_desired_count = 1` (production:
       2) and apply.
7. [ ] **Checks on the first start** (record the answers):
       - [ ] **confirm** both target groups are healthy. The Zitadel
             group checks `GET /debug/ready` with the task's address as
             `Host`, not the instance's name. If it stays unhealthy for
             that reason, change the target group's health check to the
             login group's style or to a TCP check and rely on the
             container health check (`/app/zitadel ready`), and say so
             in decision 0033. Result: `__________`
       - [ ] `https://auth.staging.<domain>/.well-known/openid-configuration`
             answers, and its `issuer` is exactly
             `https://auth.staging.<domain>`.
       - [ ] `https://auth.staging.<domain>/` redirects to
             `/ui/v2/login/`, which shows the login page.
       - [ ] **confirm** the console (`/ui/console`) works through the
             load balancer over HTTP/1.1 (it uses gRPC-web/Connect).
             Result: `__________`
       - [ ] **confirm** Zitadel's log lines (log group
             `/writ/staging/zitadel`) carry no names, email addresses or
             client addresses after a sign-in. If they do, add the keys
             to `ZITADEL_INSTRUMENTATION_LOG_MASK_KEYS` in
             `zitadel.tf`.

## 3. First sign-in and the break-glass user

1. [ ] Read the first administrator's password once:
       `aws secretsmanager get-secret-value --secret-id
       writ/staging/zitadel/first-admin-password --query SecretString
       --output text`.
2. [ ] Sign in at `https://auth.staging.<domain>/ui/console` as
       `zitadel-admin`. **confirm** the login name the console expects
       (Zitadel suffixes the organisation's domain, such as
       `zitadel-admin@writ.auth.staging.<domain>`): `__________`. Change
       the password when asked and enrol a second factor (Force MFA is
       on).
3. [ ] **Break-glass user** before anything else, as Zitadel advises: a
       service user with the instance role **IAM_OWNER** and a personal
       access token. Keep the token offline in the password manager, with
       the masterkey. It is for when the console or Login V2 is broken.
4. [ ] **Named administrators**: a human user for each operator (two at
       least), each with IAM_OWNER, a second factor, and a recovery plan.
       Then deactivate `zitadel-admin`.

## 4. Organisation, project and applications

The first setup made the organisation **Writ**. It holds the operators,
the Writ project and, for now, every person who signs in to Writ (staff
and volunteers of every tenant; Writ's own tenants are not Zitadel
organisations).

- [ ] **Project** `Writ`. Its resource ID is the API's audience: set
      `oidc_audience` in `terraform.tfvars` and apply (the API's tasks
      pick it up at the next deploy).
- [ ] **Web application(s)**: as `zitadel-web-app.md`, section 1, with
      staging's hosts: PKCE, Authorization Code and Refresh Token, token
      type **JWT**. Development mode only on an application for
      `localhost` and previews, never on staging's or production's.
      Client ID: `__________`.
- [ ] **devtoken**: a Native application with the **Device Code** grant
      and token type **JWT** (`zitadel-smoke-test.md`, step 1). Client
      ID, for developers' `OIDC_DEVTOKEN_CLIENT_ID` against staging:
      `__________`.

## 5. MFA policy and token lifetimes

Setup created the instance with these (`zitadel.tf`,
`zitadel_setup_environment`). Check each in the console (Default
settings) and note what you see:

- [ ] **Login behaviour**: Force MFA on; Register allowed off (until
      sign-up opens); external identity providers none. Opening sign-up
      (Google, Microsoft, passkeys, Register allowed on) follows
      runbooks/zitadel-web-app.md, "Opening sign-up" (decision 0067).
- [ ] **Languages**: English (default) and French only.
- [ ] **OIDC token lifetimes**: access token 1 hour; refresh token
      expiration and idle expiration at least 12 hours (Zitadel's defaults,
      90 and 30 days, are kept). Values: `____`, `____`, `____`.
- [ ] **Lockout**: set a maximum of password attempts (for example 5),
      with an operator to unlock. Zitadel's own defence is otherwise a
      delay; the firewall's `AuthRateLimit` rule is the other.
- [ ] `OIDC_REQUIRE_MFA`: Terraform turns it on (with `mfa`) only with
      `own_sign_in_enabled`, whose introspection application (section 6)
      tells the API how each sign-in was made. Access tokens themselves
      carry no authentication-method claim (decision 0004).

## 6. Writ's settings

- [ ] `oidc_audience` (step 4) applied. `OIDC_ISSUER` needs nothing: the
      staging module takes it from Zitadel (output `oidc_issuer`).
- [ ] The web app's `OIDC_ISSUER` and `OIDC_CLIENT_ID` for staging
      (`zitadel-web-app.md`, section 3).
- [ ] Run `zitadel-smoke-test.md` and `zitadel-web-app.md` against
      staging's Zitadel, with their **confirm** items afresh: Login V2 and
      a self-hosted instance may differ from what Zitadel Cloud did
      (audience, no `amr`, refresh for a PKCE web app, French login,
      sign-out without an ID token).
- [ ] Rows in local and development databases keyed on Zitadel Cloud's
      subjects are stale: reset those databases.
- [ ] Writ's own sign-in pages (decision 0069), when they are turned on
      with `own_sign_in_enabled`: in the console, a **machine user**
      `writ-signin` in the instance's organisation, given the instance
      role **IAM_LOGIN_CLIENT** (Instance -> Managers), and a personal
      access token for it, which goes in the secret
      `writ/<env>/app/signin-zitadel-token`. `signin-state-key` and
      `signin-client-key` each get `openssl rand -base64 32`; the client
      key also goes to the web app as `SIGNIN_CLIENT_KEY`. In the Writ
      project, an **API application** `Writ API` with authentication
      **Basic**: its client ID goes in
      `writ/<env>/app/signin-introspection-client-id` and its secret,
      shown once, in `signin-introspection-client-secret` (pipe it in;
      never paste it anywhere else). Make it before the first sign-in:
      Zitadel lists a project's applications in each token's audience
      when the token is made, and answers introspection only for tokens
      that name it. With it the API asks Zitadel about each token and
      refuses logins a password reset ended (decision 0069). The token can
      finish anyone's sign-in: keep it nowhere else, and make a new one
      if it may have leaked. Set `signin_passkey_domain` once the
      domain is chosen, before anyone makes a passkey. Then switch
      Zitadel to the pages as `zitadel-web-app.md` says ("Writ's own
      sign-in pages"): `zitadel.tf` turns "Login V2 required" on for the
      first start, and it must be turned off for the web application's
      own login setting to count.
- [ ] Once both pass, **delete the Zitadel Cloud instance**, so no copy
      of the team's names and addresses stays in the US. Note the date in
      decision 0033.

## 7. Email through SES (SMTP)

Zitadel sends its own mail (address verification, password reset,
initial password, one-time codes by email if allowed). It goes through
SES's SMTP interface in ca-central-1, from Writ's verified domain.
Terraform does not create the credentials, so the key is never in state.

1. [ ] In IAM, by hand: a user `writ-staging-zitadel-smtp` with only this
       inline policy (the address is output `zitadel.smtp.from`):

       ```json
       {
         "Version": "2012-10-17",
         "Statement": [{
           "Effect": "Allow",
           "Action": "ses:SendRawEmail",
           "Resource": "*",
           "Condition": { "StringEquals": { "ses:FromAddress": "no-reply@<domain>" } }
         }]
       }
       ```

2. [ ] Create SMTP credentials for it: SES console → SMTP settings →
       Create SMTP credentials, or an access key converted to an SMTP
       password as AWS documents (SES does not accept temporary
       credentials for SMTP). AWS now also recommends Mail Manager SMTP:
       compare before choosing.
3. [ ] In Zitadel's console, Default settings → SMTP provider → Amazon
       SES or generic SMTP: host and port `zitadel.smtp.host`
       (`email-smtp.ca-central-1.amazonaws.com:587`), TLS on, user the
       access key ID, password the SMTP password, sender
       `zitadel.smtp.from`, name `zitadel.smtp.from_name` ("Writ").
       Activate it and send the test message. Zitadel stores the password
       encrypted with the masterkey; do not keep it elsewhere.
4. [ ] The SES identity has **no default configuration set**, so these
       messages never reach the worker's bounce queue; bounces still go to
       the account's suppression list. Check `docs/decisions/0028-ses.md`
       agrees before setting one.
5. [ ] Read each message template in English and French (Default
       settings → Message texts) and fix anything that reads oddly.
6. [ ] Rotate the access key yearly (calendar reminder).

## 8. Upgrades

Zitadel releases often. Watch its releases and security advisories: take
security fixes within a week, other patches monthly, minor versions after
reading the notes. Staging first, a few days of use, then production.

1. [ ] In one pull request: `infra/zitadel/release.json` and the module
       defaults `zitadel_version` and `zitadel_image_digests`, with the new
       tag and the two multi-architecture index digests
       (`docker buildx imagetools inspect ghcr.io/zitadel/zitadel:<tag>`
       and `zitadel-login:<tag>`; both must list linux/amd64 and
       linux/arm64). Also the image tags in `docker-compose.yml`. The plan
       test fails if Terraform and the file disagree.
2. [ ] Merge, then **apply** (a person): Terraform registers task
       definitions naming the new tag. The service keeps running the old
       revision.
3. [ ] **Manual snapshot** of Zitadel's database:

       ```sh
       aws rds create-db-snapshot --region ca-central-1 \
         --db-instance-identifier writ-staging-zitadel \
         --db-snapshot-identifier writ-staging-zitadel-before-<tag-with-dashes>
       ```

4. [ ] Run **Zitadel setup and upgrade** with **snapshot taken** ticked.
       It checks the task definitions name the new version, builds and
       copies the images, runs setup and waits, then rolls the service
       (both containers, same version) and waits for it to be stable. A
       failure before the rollout leaves the old version serving.
5. [ ] Sign in to staging and run the first calls of the smoke test.

There are no down migrations. Going back means restoring the snapshot
(section 9) and pinning the old version again.

## 9. Backups and the restore test

- RDS automated backups with point-in-time recovery: 7 days in staging,
  30 in production (`zitadel_db_backup_retention_days`), in ca-central-1
  only; deletion protection and a final snapshot. With office hours the
  backup window is inside working hours (a stopped instance is not
  backed up).
- Zitadel is event-sourced and its binary stateless: the database is the
  whole backup. A restore needs the **same masterkey** and the same
  external domain.

**Restore test, on staging, before the pilot** (Zitadel's production
checklist asks for one):

1. [ ] Note a change made at a known time (for example, create a test
       user), then a second change a few minutes later.
2. [ ] Restore to a new instance, at a time between the two:

       ```sh
       aws rds restore-db-instance-to-point-in-time --region ca-central-1 \
         --source-db-instance-identifier writ-staging-zitadel \
         --target-db-instance-identifier writ-staging-zitadel-restore \
         --restore-time <UTC time> \
         --db-subnet-group-name writ-staging-zitadel \
         --vpc-security-group-ids <the zitadel database security group> \
         --db-parameter-group-name <the zitadel parameter group>
       ```

3. [ ] Point `writ/staging/zitadel/database-url` at the restored host (a
       new secret value with the same password; for a real restore, also
       move the instance into Terraform: rename it in place of the old one
       or import it), run the setup task, and roll the service
       (`aws ecs update-service --cluster writ-staging --service
       writ-staging-zitadel --force-new-deployment`).
4. [ ] The first change is there and the second is not; sign-in works
       with the same masterkey.
5. [ ] Put the secret back, roll the service again, and delete the
       restored instance (`--skip-final-snapshot`). Note the date and the
       time it took here: `__________`

Anything after a restore point is gone (new accounts, password changes,
second factors). Writ's own data is untouched; a user whose account
vanished gets 401 and is invited again.

## 10. Rotations

- **The zitadel role's password, the first administrator's password and
  the login cookie secret**: raise `zitadel_credentials_version`, apply,
  run the bootstrap task again (new role password), then roll the service.
  Rotating the cookie secret signs people out of the login UI only.
- **The login UI's token** expires on
  `zitadel_login_client_pat_expiration` (calendar reminder a month
  before): make a new token for `login-client` in the console, put it in
  `writ/staging/zitadel/login-client-pat`, roll the service, then revoke
  the old token.
- **The masterkey** is never rotated: it cannot be changed once setup has
  run without losing the encrypted data.

## 11. Staging's hours, the firewall and alarms

- **Hours.** Zitadel's service and database follow staging's office
  hours. While staging is off nobody can sign in to it; developers use
  the local Zitadel (`zitadel-local.md`).
- **Firewall.** Staging's web ACL counts; on the auth host the body
  rules (core rule set, SQL injection) count too
  (`zitadel_waf_body_rules = "inspect"`), and `AuthRateLimit` counts POSTs
  to `/oauth/v2/token` and `/ui/v2/login/` per address. Before
  production: read the WAF log (output `waf.log_group`) for counted
  requests to the auth host, sign in, reset a password and use the
  console a few times, and decide per rule as for the webhook. Production
  starts with `zitadel_waf_body_rules = "skip"`.
- **Alarms** (to the alarms topic): no task running, unhealthy and no
  healthy targets on both target groups, the 5xx rate on the auth host,
  ERROR lines in Zitadel's log, and its database's CPU, storage, memory
  and connections. Muted while staging is off.

## Until staging's instance runs

Development used Zitadel Cloud (a US region) until now. Until staging's
own instance passes section 6, developers who still need a shared
instance may keep using the Cloud development instance with fictional
accounts only; new work uses the local Zitadel (`zitadel-local.md`). The
Cloud instance is deleted at the end of section 6.
