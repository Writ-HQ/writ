# Before launch

Things that are deliberately not done yet and must be before real
campaign data is in the system. Each item names where the decision was
made. Add to this list whenever something is deferred with the words
"before the pilot" or "before launch"; tick an item only when it is done
and verified, with the date.

## Before the penetration test (week 15)

- [x] **MFA is verified by the API, not only by Zitadel.** Done
      2026-12-16: the API asks Zitadel about each token (introspection),
      whose answer carries `amr`; with `own_sign_in_enabled` Terraform
      sets `OIDC_REQUIRE_MFA` with `mfa` (decision 0069, "Signing out
      everywhere"). The history below is kept. Today Zitadel's
      Force MFA policy is the only enforcement, because access tokens
      carry no claim saying how the user signed in. Add that claim with a
      Zitadel action, read its real values from a token (never from
      documentation), then set `OIDC_REQUIRE_MFA`, `OIDC_MFA_CLAIM` and
      `OIDC_MFA_METHODS`. The check is already built and tested.
      See decisions/0004 and runbooks/zitadel-smoke-test.md, step 5.
      **Update 2026-12-11 (decision 0069):** Zitadel's documentation says
      access tokens never carry `amr` and the `preaccesstoken` action is
      not given the session, so this cannot be done as written. The web
      app now refuses a sign-in whose ID token shows no second factor
      (`SIGNIN_REQUIRE_MFA`), which covers every sign-in through Writ's
      pages; the device flow goes through Zitadel's own UI. Before the
      penetration test: decide whether that is enough, or whether the
      API also needs a check (for example Writ recording each completed
      sign-in for the `preaccesstoken` action to read).
- [ ] **Writ's own sign-in: what an attacker can learn about addresses**
      (decision 0069, phase 1a). Every address now gets the same first
      step, a passkey offered to all (done 2026-12-16), but only a real
      account can be locked. Decide with the penetration testers whether
      the per-login limit is enough.
- [ ] **Rate limiting (REDIS_URL) is on before sign-up opens** (decision
      0069, phase 4). Creating an account emails a code to any address
      typed; without Redis nothing limits how many.
- [x] **Decide whether invited people may create an account while sign-up
      is closed** (decision 0069, phase 4). They may, with their
      invitation's link and address. Done 2026-12-11.
- [x] **End open sessions when a password is reset** (decision 0069,
      phase 3). Zitadel keeps refresh tokens working after a reset, so
      whoever was already signed in stays in. Done 2026-12-16: the API
      refuses every login that started before the reset (code
      `session_ended`), by the sign-in time introspection gives.
- [ ] **Fill the introspection secrets before own sign-in is turned on**
      (decision 0069, "Signing out everywhere"): an API application in
      the Writ project (runbooks/zitadel.md, section 6). Without them the
      API logs a warning, a reset ends no other login, and with
      `OIDC_REQUIRE_MFA` on every request is refused. Staging: done
      2026-12-16 (application `Writ API`; a real passkey sign-in went
      through, no token refused). Production: still to do, in step 6 of
      runbooks/production.md, before its first sign-in.
- [x] **Email a person when a way to sign in is added or removed**, while
      signing in or in Settings (decision 0069, phases 2a and 2b), or a
      Google, Microsoft or Facebook account is connected (phase 5). A
      password alone adds the first second step to an account that has none, as Zitadel's own login allows;
      an email saying so (in their language) lets the owner notice one
      they did not add. Done 2026-12-16 (job `signin.method_changed`;
      decision 0069, "Telling people their sign-in changed").
- [x] **Writ's own sign-in checked in CI against a real Zitadel**
      (decision 0069). Done 2026-12-16: the workflow "Sign-in checks"
      (.github/workflows/signin-checks.yml) runs all six check scripts,
      the browser pages and the stand-in providers included, against the
      compose Zitadel and the API, worker and web app built from the
      commit, on pull requests that touch sign-in and every night.

## Before launch

The steps that put staging in front of the pilot office, in order and
each with its check, are in runbooks/pilot.md (issue #124). Tick items
here as its checks pass.

- [ ] **AI assistants: Bedrock set up** (decision 0094), before
      `assist_enabled` anywhere: set the account's Bedrock data
      retention to none in ca-central-1 and ca-west-1 (and check that
      Haiku 5.5 and Sonnet 5.5 accept it), enable the two models,
      confirm their Canada prices on AWS's Bedrock pricing page, and
      raise the account's tokens-per-minute quota if the pilot needs
      it. Each is an account change: ask first. Then try each assistant
      on Claude with made-up data (so far only Amazon Nova Lite has run
      them, decision 0100), including an email that asks for help and
      also holds planted instructions: it must still be casework. For
      Ask Writ, run its 66 questions on Claude and read every answer
      and plan (`ASK_TRIAL=1`, api/internal/e2e/ask_trial_test.go;
      decisions 0102 to 0104).

- [ ] **A lawyer looks at Ask Writ's emails** (decision 0104): one
      person may send up to 25 similar emails at once from their own
      mailbox, with no unsubscribe link, to people who have not opted
      out but were never asked. Ask whether that needs consent or an
      unsubscribe line under CASL, for an office and for each other
      kind of organisation.

- [ ] **Production is set up** (decision 0085,
      runbooks/production.md): writhq.ca's DNS in Route 53, the
      `environment` cost allocation tag active, applied, its own
      Zitadel, secrets and roles, the GitHub environment `production`
      with required reviewers, and a first release approved and
      checked at https://www.writhq.ca.

- [ ] **Load map data in staging** (decision 0075,
      runbooks/geodata.md): the federal ridings, the postal areas and
      the Open Database of Addresses for the pilot office's province,
      then check that its people are placed mostly by address. Until
      then every household says "not placed".
- [ ] **Give production the full basemap** (decision 0075,
      runbooks/geodata.md "The basemap"): staging has, since
      2026-12-30, a smaller one: all of Canada to zoom 10, and streets
      only around 33 cities. Production needs the full file (about
      21 GB), made on a machine with a fast connection.
- [ ] **Check the licences of map data** (decision 0075): record the
      Open Database of Addresses' licence from its download page, check
      each provincial boundary file's licence before loading it, and
      credit OpenStreetMap (ODbL) wherever its points are shown; the
      map page's credit links to its copyright page, and a lawyer
      should confirm that is enough for the basemap.
- [ ] **A lawyer reviews the breach pages** (decision 0070): the
      wording of the steps, Writ's risk suggestion, the drafted notice
      to the people affected, the commissioners' names and which one a
      province suggests, and whether breach records should ever be
      purged. Until then the pages say they are not legal advice.
- [ ] **Self-service sign-up stays closed until these are done**
      (decision 0067). `TENANT_SELF_SERVE` and `TENANT_TRIALS`
      stay off in every deployed environment, and
      Zitadel's Register allowed off, until: billing is on (#123), so a
      trial has something to end in; runbooks/zitadel-web-app.md,
      "Opening sign-up", is done (Google, Microsoft, passkeys checked
      against Force MFA, Zitadel's limits noted); `ABUSE_EMAIL` names an
      address someone reads; and someone at Writ is named to review
      large first mailings each working day.
- [x] **A screen for reviewing mailings.** Platform admins approve or
      refuse a trial's large first mailing in the admin panel
      (`/app/admin/reviews`; decision 0076), linked from the workspace
      menu, so a reviewer never needs a token. Done
      2026-12-11 (issue #167), not yet used on staging. See
      decisions/0067.
- [ ] **Decide what a suspended workspace's public pages do**
      (decision 0077). Suspending makes a workspace read-only and stops
      what its team sends, but its signup forms, petitions and
      volunteer shift pages still take sign-ups and email their
      confirmation links. Decide whether a suspension should close
      them, before the first suspension for abuse.
- [ ] **Check closing an account against a real Zitadel** (decision
      0078). The local check (v4.21.0) showed the login client can
      update and deactivate a user but not delete one. Check this on
      the deployed instance, and that a closed account's providers'
      accounts can sign up again.
- [ ] **Workspace payments stay off until #123 answers data residency.**
      Payment links now use each workspace's own Helcim account, once
      or every month (decisions 0088 and 0089). Set `PAYMENTS_TOKEN_KEY` in no deployed
      environment until #123 says it is acceptable, and for which
      workspace kinds; it is not in Terraform yet. Then follow
      "Workspace payments" in runbooks/helcim.md on a Helcim developer
      test account: nothing has run against real Helcim yet, only the
      stand-in and a fake API. Still open:
      - Ask Helcim whether their acceptable use policy allows a platform
        to take payments with API tokens its customers paste, and for
        which kinds of organisation (advocacy groups, charities,
        businesses).
      - Check on the test account that the token's access as Settings →
        Payments lists it (General Read & Write, Transaction Processing
        "Positive Transaction") can start a purchase and read its
        transaction back, by id and by invoice number, and that Helcim
        takes invoice numbers like `WRIT-0123456789AB`.
      - Monthly payments (decision 0089), on the test account: that
        this access can make a payment plan and subscriptions (or
        whether Settings Read is needed); that HelcimPay.js keeps the
        customer code Writ sends and the transaction carries it back;
        that a subscription takes a `dateActivated` a month ahead; the
        status words Helcim uses for a subscription's payments
        (`approved`, `declined`, ...) and for a cancelled subscription;
        and whether a month already queued is still taken when a
        subscription is cancelled.
      - Disconnecting the Helcim account leaves its subscriptions running
        in Helcim, and Writ stops reading them back. Decide whether
        disconnecting should stop them first.
      - Refunds made in Helcim do not show in Writ; a refunded payment
        stays paid. Decide whether Writ reads them back.
      - Receipts: Writ sends Helcim no payer email, so Helcim sends no
        receipt. Decide whether to send it, or have Writ email one.
- [ ] **Billing stays off until #123 settles Writ's tax registration**
      (GST/HST, and QST for Quebec). Set `BILLING_HELCIM_TOKEN` in no
      deployed environment until then; the `BILLING_*` settings are not
      in Terraform yet. Then follow runbooks/helcim.md: a Helcim
      developer test account first, Helcim's tax table, the API token
      with the web app's address on its checkout list, the two payment
      plans, retries and customer emails, the webhook, and the check
      against the test account. Nothing has run against real Helcim
      yet, only the stand-in and a fake API. Still open (decision
      0087):
      - Tax by province: Helcim's customer tax needs the customer's
        province, which Writ does not send (the customer carries the
        workspace's name only). Decide with whoever answers #123
        whether merchant-location tax is acceptable, or whether Writ
        asks owners for a billing province.
      - Receipts and failed-payment emails: Helcim sends them only to
        a customer with an email address, and Writ sends none. Decide
        whether to add the owner's address, with their say, or have
        Writ email them itself.
      - What Helcim does with a payment already queued when a
        subscription is cancelled, and whether cancelling takes effect
        at once (Writ keeps the workspace on until the paid time
        ends). Check it on the test account.
      - Ask Helcim whether their acceptable use policy covers political
        offices and campaigns as Writ's customers (the payer is the
        workspace, not a donor), and check the name on card
        statements.
      Data residency: Helcim stores data in Canada and the United
      States (PCI DSS Level 1); #123's answer must cover it. See
      decisions/0087.
- [x] **Stripe Connect platform terms.** No longer needed: workspace
      payments moved to each workspace's own Helcim account (decision
      0088), so Writ is not a Stripe Connect platform.
- [x] **Pictures of deleted signup forms.** Done 2026-12-11: `purge
      retention` deletes the picture file of a form deleted more than 90
      days ago and clears it from the form (decision 0045).

- [ ] **Zitadel is self-hosted in AWS ca-central-1.** Development uses
      Zitadel Cloud in a US region. Names, email addresses and sign-in
      history of campaign staff are personal data, and the project's rule
      is that all data stays in ca-central-1. Moving changes the issuer
      URL, so every token and the `OIDC_ISSUER` setting change with it;
      users are matched by subject identifier, so plan how existing
      accounts carry over. See decisions/0004.
      Plan accepted 2026-12-04 (issue #86): decisions/0033. Terraform,
      the setup workflow and a local Zitadel are written but not applied;
      bring staging's up with runbooks/zitadel.md, then production's,
      run both smoke tests against them, and delete the Zitadel Cloud
      instance.
- [ ] **Revisit the landing page's sky-blue palette.** Kept for now by
      decision on 2026-11-22. Pale blue is close to one party's colours,
      and the project rule is to stay non-partisan in colours.
- [ ] **The landing page's claims are true.** It says supporter data never
      leaves Canada, which depends on self-hosting Zitadel in ca-central-1
      (above), and it describes features still on the roadmap (email,
      social inbox, consent, retention) as if available. Check every claim
      against what ships before the page is public.
- [ ] **Platform admins must hand over ownership and remove their own
      membership after onboarding a campaign.** Creating a tenant makes
      the creator its owner, so whoever onboards a campaign can read
      everything in it until they leave. The API can now do the whole
      hand-over: invite the office's own person as owner, and leave once
      they have joined (decisions/0009 and 0010). Keep a list of tenants
      a platform admin still belongs to, and clear it before any real
      campaign data goes in. See decisions/0005.
- [ ] **Access token lifetime is an hour or less** in the production
      Zitadel. See decisions/0004.
- [x] **The kill switch (`users.disabled_at`) has admin tooling,** so
      that shutting an account out does not need database access:
      platform administrators lock and unlock accounts through the API.
      Done 2026-12-02, tested end to end. See decisions/0021.
- [ ] **The admin panel's system health reads right on staging:** the
      scheduled `purge retention` records its runs (no overdue warning
      the morning after), the worker's providers show SES and GuardDuty,
      and Redis answers. See decisions/0079.
- [ ] **Writ's own error tracking works on staging:** an API error shows
      in the admin panel's Errors tab with its workspace and account,
      the worker's failed jobs show there, and with
      `error_reports_enabled` and `ERROR_REPORT_KEY` on the web app, its
      server errors too, and a platform admin with a verified address
      gets the alert email within 15 minutes. See decisions/0080.
- [ ] **The staging infrastructure has been applied and a deploy has run
      end to end.** It is validated and plan-tested only.
      See decisions/0003.
- [ ] **Load balancer access logs, a web application firewall and
      alarms** (5xx rate, unhealthy targets, database CPU and storage).
      Written in Terraform 2026-12-04 (issue #80): access logs to a
      private bucket kept 90 days, AWS WAF with four AWS managed rule
      groups and a rate limit, logged to CloudWatch with credentials
      redacted, and alarms on 5xx rates, targets, the database and
      Redis. Plan-tested only; still to apply, to confirm the access log
      test file and an alarm email arrive, and to run staging's firewall
      in count mode against real traffic (imports, long mailings, the
      Meta webhook, one-click unsubscribe) before switching it to block.
      See decisions/0003 and the staging runbook.
- [ ] **The error tracker's host is chosen and reporting is on.** The API,
      worker and web app report panics and unexpected errors, scrubbed of
      personal data, to any Sentry-compatible service through
      `SENTRY_DSN` (decision 0040). sentry.io has no Canadian region:
      choose self-hosted Sentry or GlitchTip in ca-central-1, or a hosted
      service after a privacy review. Then set the DSN secret, turn on
      `sentry_enabled`, set `NEXT_PUBLIC_SENTRY_DSN` in the web build,
      and check that a test error arrives with nothing personal in it.
- [x] **Rate limiting** of unauthenticated requests. Per address without a
      token, per user with one, counted in Redis. Done 2026-12-02, tested
      with a stand-in Redis. See decisions/0004 and 0021.
- [ ] **Redis runs in staging and production** (ElastiCache in
      ca-central-1, encrypted, in the private subnets) and the API has
      `REDIS_URL` and `TRUSTED_PROXY_HOPS=1`. Without it nothing is rate
      limited. Written in Terraform 2026-12-04 (Valkey, TLS and a
      password, URL as a secret) and plan-tested only; still to apply,
      and to check from a staging task that requests are counted. See
      decisions/0003 and 0021.
- [x] **A privileged, audited purge path** for privacy deletion requests
      and retention limits, covering `audit_log` and `security_events`.
      `cmd/purge`, as writ_owner only. Done 2026-12-02, tested against the
      database. See decisions/0002 and 0021.
- [ ] **`purge retention` runs daily** as a scheduled ECS task from the
      API image (`/purge retention`, `DATABASE_URL` for writ_owner), with
      an alarm when it fails. Written in Terraform 2026-12-04 (EventBridge
      Scheduler, 03:30 Toronto time; alarms on a failed run and on a run
      not started) and plan-tested only; still to apply, confirm the alarm
      emails, and watch a first run. See decisions/0003 and 0021.
- [x] **An erased person stays erased.** Erasing keeps a fingerprint
      (HMAC-SHA256 under `ERASURE_KEY`, with the tenant) of each address
      and phone number; an import skips a row with any value that matches
      one and belongs to no one live, and a restore of a deleted copy
      with such a value is refused (`person_erased`). Done 2026-12-04,
      tested end to end and against the database. See decisions/0021.
- [ ] **`ERASURE_KEY` is provisioned** for staging and production: 32
      random bytes in base64 (`openssl rand -base64 32`), one per
      environment, in AWS Secrets Manager, passed to the API, the worker
      and the `purge` task (the ECS task definitions in /infra pass no
      application secrets yet). The API and the worker refuse to start
      without it, so this blocks the first deploy. Back it up with the
      database's backups but apart from them: losing it means erased
      people's fingerprints stop matching, and a copy kept with the
      database defeats it. Never change it except by the rotation in
      decisions/0021. Terraform now creates the empty secret
      (`<project>/<environment>/app/erasure-key`, refused on destroy) and
      passes it to all three (2026-12-04, plan-tested only); still to do
      by a person: put the value and the backup, as the staging runbook
      says (step 5b).
- [ ] **The retention periods are confirmed by a lawyer:** 90 days for
      deleted people and cases, 30 days for import files, two years for
      the audit log and security events. See decisions/0021.
- [ ] **Production uses one NAT gateway per zone and a multi-AZ
      database.** See decisions/0003. Production keeps the environment
      module's defaults for issue #81's savings: NAT gateways (not the
      NAT instance), on-demand Fargate for the worker, and no
      `office_hours`.
- [ ] **Production's CPU architecture is decided** once staging has run
      on Graviton (ARM64) for a few weeks: set `cpu_architecture =
      "ARM64"` for production too unless staging showed a problem. The
      deploy workflow builds for whichever the task definitions name.
      See decisions/0003 (update for issue #81).
- [ ] **Staging's working hours have run against real AWS** (issue
      #81): the database stop and start schedules (the universal target's
      `DbInstanceIdentifier` input spelling), the services' scheduled
      actions, the alarm mute rules (no email overnight, an email at 08:20
      when a morning start fails), the purge at 08:30, the NAT instance
      passing traffic, and the worker on Fargate Spot. See
      runbooks/staging.md.
- [ ] **Web sign-in has run end to end against Zitadel, before the
      pilot.** It is tested against a fake identity provider only. Work
      through runbooks/zitadel-web-app.md, including the points to
      confirm (refresh tokens for a PKCE web application, French in the
      hosted login, sign-out without an ID token). See decisions/0011.
- [ ] **Production sign-in has its own Zitadel application with
      Development mode off,** and exact https redirect URIs. The
      development application allows http and patterns, for localhost
      and Vercel previews. Each environment has its own SESSION_SECRET.
      See runbooks/zitadel-web-app.md.
- [ ] **The worker runs in staging and production** as its own ECS
      service, from the same image with `/worker` as the command, with
      `DATABASE_URL` for writ_app and alarms on failed jobs. On in the
      staging Terraform and deployed by the workflow after the API
      (2026-12-04), with alarms on jobs failed for good and on no task
      running; plan-tested only, still to apply and watch an import
      commit on staging. See decisions/0003 and 0019.
- [ ] **Imported and exported files are in S3,** under tenant-prefixed
      keys the database checks, uploaded through the API and downloaded
      through five-minute presigned links (2026-12-04). The bucket, its
      lifecycle rules and the task roles' access are in Terraform,
      plan-tested only: still to apply, then upload, check, commit and
      export on staging and download through the link. See
      decisions/0032.
- [x] **Invitations are sent by email,** in English and French,
      through SES and the background worker, queued in the same
      transaction as the invitation. Done 2026-12-04; the inviter can
      still ask for a link instead. Not yet sent through real SES (that
      waits on the SES setup above). See decisions/0010.
- [ ] **Email goes through Amazon SES in ca-central-1.** The SES sender
      is written (package messaging/ses, 2026-12-03, tested against a
      stand-in only) and Terraform's `mail` variable gives the API
      `MAIL_FROM` and the worker its settings and task-role permissions
      (`ses:SendEmail` and `ses:SendRawEmail` on the identity and the
      configuration set, only from `MAIL_FROM`). Still to do, by a person,
      following decisions/0028 "Setting up SES for staging": verify the
      sending domain with DKIM, a custom MAIL FROM domain (SPF) and
      DMARC; create the configuration set (bounces suppressed, not
      complaints; no open or click tracking); request production access
      to leave the sandbox; fill `mail` in Terraform and have a person
      apply it; send to the SES mailbox simulator and check the results.
      `MAIL_DIR` (the file stand-in) must never be set in a deployed
      environment; the worker refuses both at once. Staging done
      2026-12-15 except the last check; production access granted
      2026-12-15 (out of the sandbox); production's own setup still to
      do. See
      decisions/0022 and 0028.
- [ ] **SES's bounces and complaints reach Writ** before the first real
      send. The intake is written (2026-12-03, tested against stand-ins
      only): the worker reads the SQS queue, checks each SNS signature
      and topic, and passes the events to messaging.ApplyEvents; the
      worker's role may `sqs:ReceiveMessage` and `sqs:DeleteMessage` on
      the queue. Still to do: create the SNS topic, the SQS queue with
      its dead-letter queue and their policies, and the subscription
      (raw message delivery off), as decisions/0028 lists; add alarms on
      the bounce and complaint rates and on the dead-letter queue; check
      with the mailbox simulator that a bounce suppresses and a complaint
      opts out. Without it, bounced addresses are mailed again and
      complaints do not opt people out, which harms the domain's
      reputation and breaks CASL. Staging done 2026-12-15 (simulator
      events reach the worker; alarms set); still to check: a bounce
      suppressing and a complaint opting out in Writ, and production's
      own setup. See decisions/0022 and 0028.
- [x] **The unsubscribe page exists** at /[locale]/unsubscribe in the web
      app, in English and French: it reads the link with
      `GET /v1/unsubscribe`, unsubscribes only when the person presses a
      button (`POST`), and says a test message's link (token `test`) does
      nothing. Every message links to it. Done 2026-12-02, checked in a
      browser against a stand-in API only. See decisions/0022 and 0023.
- [ ] **The public pages can reach the API.** Terraform's `web_url`
      gives the API `WEB_URL` and the output `public_api_url` is the
      value for the web app's `NEXT_PUBLIC_API_URL` (2026-12-04,
      plan-tested only). Still to do: deploy the web app built with it,
      set `web_url`, so that signup forms,
      confirmation links and unsubscribe links work from the browser. If
      the web app gets a Content Security Policy, its `connect-src` must
      allow the API. Then sign up, confirm and unsubscribe once on staging
      end to end. See decisions/0023.
- [ ] **A lawyer has read the signup form's wording** in both languages:
      the consent box, what the page says about who is asking (the
      tenant's name, postal address and email from its mail settings), and
      the confirmation email. See decisions/0023.
- [x] **A person's access report includes their petition signatures**
      with the postal code and comment they gave (`GET
      .../people/{id}/petition-signatures`). See decisions/0068.
- [ ] **Ask again when the terms change.** Writ records who agreed to
      which version at sign-up (table terms_acceptances, decision 0074),
      but someone who signed up before a change is not asked to agree to
      the new version. Decide with the lawyer whether a change needs a
      fresh agreement, and if so ask for it at sign-in.
- [ ] **The legal pages cover the Writ product, not only the website.**
      The terms and privacy policy people agree to at sign-up still say
      they are about the website and the waitlist, and that separate
      terms will apply to the product. A lawyer writes the product's
      terms before sign-up opens. See decisions/0074.
- [ ] **A lawyer has read the petition page's wording** in both
      languages: what it says about who is asking and the confirmation
      email, as for signup forms. See decisions/0068.
- [ ] **A lawyer has read the event page's wording** in both languages,
      and confirmed that emails about an event someone answered
      (confirmations, reminders, a cancellation) may go to a person who
      opted out of email. Bounced and complained addresses get none.
      See decisions/0071.
- [ ] **Signup spam is watched** during the pilot: requests per form and
      address, links never confirmed. Revisit the 30-an-hour limit and the
      decision against a CAPTCHA if forms are abused. See decisions/0023.
- [ ] **Click tracking is turned on or left off.** Opens are never
      counted; clicks only with `mail.track_clicks` (off by default). To
      turn it on: update the privacy policy's paragraph, add Click to the
      configuration set's events, and consider a custom tracking domain.
      See decisions/0044.
- [ ] **How long mailing recipients' addresses are kept** is decided and
      enforced by `purge retention`. Today they stay until the person is
      erased or purged. See decisions/0022.
- [ ] **The web app's Meta login is set up.** Set `META_APP_ID` in the
      web app, register `<APP_URL>/en/app/inbox/connect` and
      `<APP_URL>/fr/app/inbox/connect` as redirect URIs, and keep the
      scopes in web/src/lib/inbox/inbox.ts equal to the Graph API client's
      permissions (decision 0029; a test pins them). `META_STAND_IN` must stay off in production (it is ignored
      there). See decisions/0027.
- [ ] **Writ's Meta app is real.** The Graph API client is written
      (decision 0029). The app exists (2026-12-18: Business type, in
      Writ's business portfolio, Development mode, with Facebook Login for
      Business and the staging redirect URIs; Meta allows `localhost`
      by itself in Development mode). Staging has Meta on (2026-12-19:
      Terraform's `meta`, its three secrets filled, the webhook verified
      with the Page fields `messages`, `message_echoes`, `standby`,
      `feed`). docs/runbooks/meta-facebook-test.md, run on staging with a
      test Page, passed: the webhook's verification and signature, the
      login dialog with `scope`, connecting, the history import, a reply
      and a scheduled post. **Next:** fill in App settings → Basic and
      switch the app to Live (still role users only without App Review),
      then check live messages and comments and that the Graph message
      id equals the webhook's `mid` (decision 0039). An unpublished app
      gets only the dashboard's test webhooks. Remaining: Business
      Verification (Meta offers it only once the app asks for advanced
      access); the Instagram webhook fields `messages`, `comments`, and
      "Require App Secret"; App Review for
      every permission in decision 0029, `instagram_content_publish` for
      Instagram posts (decision 0034), and `pages_read_user_content`,
      `pages_manage_engagement` and `instagram_manage_comments` for
      comments (decision 0035), and the Business Asset User Profile Access
      feature;
      publish the app; for production, a second Meta app for staging,
      since an app has one webhook callback; and
      run a real Instagram account end to end on staging,
      checking against real answers: the webhook payloads and signature,
      the error codes in decision 0029, that subscribing the Page brings
      Instagram messages, and Messenger names. See decisions/0024 and
      0029.
- [ ] **Meta App Review is submitted.** The texts, recording scripts,
      testing instructions and checklist are in
      runbooks/meta-app-review.md (2026-12-23), with five gaps to settle
      first: Facebook before Instagram, whether `business_management` is
      needed, thin demonstrations of `pages_read_engagement` and
      `pages_manage_posts`, and whether live comments need the app Live.
- [ ] **Instagram conversations are imported on connect too.** Facebook
      Pages' earlier Messenger conversations are (decision 0039). Meta lets
      only apps of a verified business read Instagram conversations
      (`platform=instagram`), so this waits for Business Verification.
- [x] **Connecting a Page without Instagram.** Done 2026-12-23
      (decision 0099): "Connect a Facebook Page" asks for no Instagram
      permission. Remaining: try it against Meta with a Page that has no
      Instagram account, and set `meta.instagram = false` in Terraform
      while App Review has granted only the Facebook permissions.
- [ ] **Meta's data deletion page is reviewed and filled in.** Meta will
      not let an app that uses Facebook Login go Live without a Data
      Deletion Request URL or a page of instructions. The page is written
      (/en/data-deletion and /fr/data-deletion, a legal page in
      web/src/content/legal): what Writ receives from Meta, and how a
      person who wrote to a Page, or who connected one, has it deleted.
      Before App Review: fill the facts it uses (entity, address,
      privacyEmail; facts.ts), have the lawyer review it with the privacy
      policy, and put its address in App settings → Basic → User data
      deletion as the "Data deletion instructions URL" (Facebook Login
      for Business's "Data Deletion Request URL" is for a callback, and
      stays empty). A signed deletion callback is not built;
      Writ keeps no Facebook profile of the person who connects a Page
      beyond the Page's key. The Deauthorize callback URL is optional; Writ
      already marks an account whose token stops working (decision 0029).
- [x] **An account whose token stopped working is shown as needing to be
      connected again.** The workers mark it (`needs_reconnect_since`),
      the inbox and posts pages name it, and connecting again clears it.
      Done 2026-12-04, tested against a stand-in Meta only. See
      decisions/0029.
- [ ] **Decide whether posts on an account that needs connecting again
      are held and requeued.** Today a queued or scheduled post on a
      marked account is still tried and fails `rejected`, and connecting
      the account again does not queue it again; the notice tells people
      scheduled posts won't go out until it is connected again. Decide
      whether to hold such posts while the account is marked and requeue
      them on reconnecting (and what to do with ones whose time passed).
      See decisions/0029.
- [ ] **Meta's terms allow a political or government Page's inbox in
      Writ,** and the privacy policy names Meta as a source of messages.
      Check Meta's Platform Terms and its rules for political and issue
      content before the first real Page is connected. See decisions/0024.
- [ ] **How long social inbox conversations and comment threads are
      kept** is decided, with the same lawyer as the other retention
      periods, and enforced by `purge retention`. Today a conversation or
      comment thread stays until it is deleted, or its linked person is
      erased or purged; a comment removed on Meta keeps only the record
      that there was one. Comments are public speech on the tenant's own
      Page but still personal information; the proposal to put to the
      lawyer is in decisions/0035 (unlinked threads with no activity for
      two years). See decisions/0024 and 0035.
- [ ] **Comments go through the real Graph API** (decision 0035). From
      staging, with a real Page and Instagram account, check against real
      answers: the `feed` webhook for comments added, edited, removed,
      hidden and unhidden, and that `from` (id and name) is in it once
      `pages_read_user_content` is granted (Writ drops a comment without
      it); whether Instagram sends anything for edits or deletions (Meta
      documents only new comments) and whether it sends the account's own
      replies; that subscribing the Page to `feed` brings the Instagram
      `comments` field too; the reply edges (`POST /{comment-id}/comments`
      on Facebook, `/replies` on Instagram), hiding (`is_hidden`, `hide`)
      and deleting, and Meta's answer for a comment already deleted
      (Writ takes code 100, subcode 33 as deleted); and whether
      Instagram comment moderation needs `ads_management` or `ads_read`
      when the person's Page role comes through a business portfolio.
- [ ] **Auto-replies run against real Meta,** on a Page and an Instagram
      account in Development mode: the instant reply and the away message
      arrive, once a day at most, and Meta's echo of each matches the
      message Writ queued. Check Meta's Messenger and Instagram messaging
      policies on automated replies (and whether either asks a page to
      say a reply is automatic) before the pilot. See decisions/0041.
- [ ] **Replying after 24 hours is decided.** Meta's `human_agent` tag
      allows 7 days but needs Meta's approval; without it, replies are
      refused after a day (`reply_window_closed`). See decisions/0024.
- [ ] **Documents on cases are scanned for malware on staging**
      (decision 0036). After applying staging: confirm the GuardDuty
      malware protection plan is active for the files bucket; upload the
      EICAR test file (renamed .pdf, with a `%PDF-` first line) and check
      it comes back `infected`, is deleted from the bucket, and is audited;
      upload a clean PDF and a phone photo (HEIC) and check they come back
      `clean` and open; check the bucket policy refuses a link to a
      document before its tag lands, and that a result left in the
      dead-letter queue raises the alarm. Read one real result event and
      compare it with the parser (internal/files/scan).
- [ ] **The pilot office agrees how long documents are kept.** Writ
      removes the documents of a case two years after it closes, and keeps
      the case (decision 0036). Ask the office whether its own records
      rules (House of Commons or the legislature's) want a different
      period, and change `Periods.ClosedCaseDocuments` if so.
- [ ] **Forwarded email is received on staging** (decision 0037). A
      person: chooses the receiving domain (a subdomain, such as
      cases.staging.example.ca, so the main domain's mail is untouched),
      verifies it in SES in ca-central-1, points its MX record at
      `inbound-smtp.ca-central-1.amazonaws.com`, sets `inbound` in
      staging's tfvars, applies, and makes the `writ-staging-cases` receipt
      rule set active (Terraform does not, as an account has one active set
      per region). Then from staging: forward a message with `[Case #N]`
      from a member's verified address, and one without, and check one is
      filed with its PDF as a document and the other waits; check mail from
      a non-member, from a member's other address, and with a spoofed From
      is refused and audited; read one real receipt notification and
      compare it with the parser (internal/mailin); check that DMARC passes
      for Gmail, Outlook and the office's own mail server, whose domain
      must publish a DMARC record (Writ refuses mail without a DMARC pass); check a
      message left in the dead-letter queue raises the alarm.
- [ ] **The pilot office tries forwarding from its own mail program**
      (decision 0037): Outlook's "Forward" and "Forward as attachment",
      Gmail's, and Apple Mail's, with a constituent's PDF and photo;
      that the text reads well, that `[Dossier no N]` works in French, and
      whether 30 days is long enough for email waiting to be filed.
- [ ] **Posts are published through the real Graph API.** `Publish` is
      written (decision 0029; the web app now asks for
      `pages_manage_posts` and `pages_read_engagement`). Remaining: pass
      App Review for both, and publish a real post on a test Page from
      staging. See decisions/0025 and 0029.
- [ ] **Posts with pictures are published through the real Graph API
      and S3** (decision 0034): App Review for `instagram_content_publish`;
      then from staging, a Facebook post with one picture and with three,
      and an Instagram post with one picture and a carousel, each with
      alternative text, checking against real answers: that Meta fetches
      the pictures from the half-hour presigned S3 links (signed with the
      worker's task role, whose temporary credentials must outlast the
      link), the container status values and timings, the error codes for
      Instagram's daily limit, a container not ready and one expired, that
      alternative text shows (`alt_text_custom`, `alt_text`), and whether
      Instagram needs `ads_management` and `ads_read` when the person's
      role on the Page comes through a business portfolio (Meta's content
      publishing page says so; Writ does not ask for them). Check too that
      the purge removes pictures on no post, and that the bucket has no
      rule that removes pictures in use.
- [ ] **Whether a post needs a second person is decided.** Today an
      owner or admin may approve their own post. Ask the first customers
      whether they want an option that the approver is never the author.
      See decisions/0025.
- [ ] **What an office may post, and when, is checked with the
      lawyer:** whether office Pages need limits Writ enforces (for
      example during an election period), or whether that is left to each
      office. See decisions/0025 and 0008.
- [x] **Office data cannot reach a campaign through a spreadsheet.**
      Exports from office tenants carry a marker, and imports into
      campaign tenants refuse a file that has it. Done 2026-12-02, tested
      end to end. See decisions/0008, 0019 and 0020.
- [ ] **An election lawyer has said whether campaigns may have the
      14-day free trial** (decision 0047). A service given free can count
      as a political contribution (product plan, Guardrails, 6). Until
      then, campaign workspaces get no trial: they start comped
      (decision 0064). Once the lawyer answers, change newBilling in
      api/internal/tenants/billing.go.
- [ ] **Self-service sign-up has its safeguards before it opens**
      (decision 0047, docs/proposals/onboarding.md): verified email,
      limits on creating workspaces, the trial's sending limit, an abuse
      report address, and Zitadel's Register allowed turned on.
- [ ] **Billing exists before the first trial ends** (decision 0047).
- [ ] **How long an expired trial's data is kept** before it is erased
      is confirmed by a lawyer. Until then a read-only workspace is kept
      as it is, and nothing erases it (decision 0064).
- [ ] **`TENANT_TRIALS` is turned on once billing is on** (decisions
      0064 and 0065). Until then new workspaces are comped, and nothing
      locks. The trial emails and the banner point owners to Settings →
      Billing, which says to contact us while billing is off.
- [ ] **An election lawyer has said which tenant kinds may share data.**
      Decision 0008 blocks office to campaign only; ask whether office to
      advocacy, or advocacy to campaign, need limits too.
- [ ] **An election lawyer has said how CASL applies to each tenant
      kind:** whether an office's, a campaign's or an advocacy group's
      messages are commercial electronic messages, and whether implied
      consent (which expires) must be told apart from express consent.
      The consent history records how consent was given, so either answer
      can be applied to it. The same answer says when a mailing may go to
      everyone who has not opted out (`require_opt_in` false) rather than
      only to those who opted in. See decisions/0013 and 0022.
- [x] **A tenant's time zone is chosen when it is created.** `POST
      /v1/tenants` takes `time_zone` (Eastern without one), and the web
      app's create-workspace form asks for it. Done 2026-12-04; see
      decisions/0030.
- [x] **Emails and exported files use the tenant's time zone.** The only
      date in Writ's emails, an invitation's expiry, is on the tenant's
      clock; mailings and signup confirmations carry no dates of Writ's
      own, and exported files no times (date fields are calendar days,
      never moved). Done 2026-12-04; see decisions/0030.
- [ ] **Google, Microsoft and Facebook sign-in, before any is turned
      on.** Built (decision 0069, phase 5) and checked with a stand-in
      only; a button shows once its provider is added to Zitadel
      (runbooks/zitadel-web-app.md). First:
      - [ ] Name Google, Microsoft and Meta in the privacy policy as
            recipients of sign-in data, and review the "not a
            subprocessor" note for Meta in web/src/lib/subprocessors.ts.
      - [ ] Register the apps: Google's consent screen and domain
            verification, Microsoft's publisher verification, and
            Facebook Login on Writ's Meta app, with App Review for
            `email`.
      - [ ] Sign in with a real account of each, connect one, create an
            account, and check the second step is asked for. Read what a
            real Google and Microsoft intent holds: the name, and an
            address marked verified.
      - [ ] Check the three buttons' logos against each company's
            branding rules.

- **Logos in the landing page band.** The Facebook and Instagram
  logos (web/src/components/landing/brand-logos.tsx, shapes from Simple
  Icons, CC0) must be checked against each owner's current brand
  guidelines (Meta's). AWS may appear
  only as the official "Powered by AWS" badge, under AWS's trademark terms.

- **Logos on the Subprocessors page.** The page shows the AWS, Zitadel and
  Neon logos (web/src/components/legal/company-logo.tsx). AWS's trademark
  terms allow its logo on other sites only with permission, apart from the
  "Powered by AWS" badge: get AWS's written permission, or replace the
  logo with the badge or the company's name alone. Check Zitadel's, Neon's,
  Vercel's and Sentry's brand guidelines too, and fill in where Sentry
  keeps the reports (errorsRegion in web/src/content/legal/facts.ts).

- **Waitlist database.** The waitlist closed on 2026-12-11 (decision
  0006) and nothing writes to its database any more, but the signups
  (names, email addresses, organisations) are still in it, in the United
  States. Decide who to write to, then export and drop it, remove
  WAITLIST_DATABASE_URL from the host, change its password, and take the
  waitlist out of the privacy policy and the Subprocessors page.

- **Accounts in the legal pages.** The site now links to log in and sign
  up. Before sign-up opens, the privacy policy must say what an account
  collects and where it is kept, and the cookie policy must list the
  sign-in cookies: both describe only the website.

- **Contact address.** The contact page's cards open an email to
  `contactEmail` in web/src/content/legal/facts.ts, which is not set:
  until it is, the message opens with nobody in "To". Set it to an
  address the team reads, and decide who answers each topic. The contact
  form these replaced (2026-12-11) saved to the contact_messages table
  of the waitlist database: answer anything left in it, then drop it.

- **Dashboard picture in the landing page hero.** Done 2026-11-30
  (decisions/0011): /app needs sign-in, and the hero frames
  /[locale]/preview, which renders the dashboard with fictional data
  only and reads no session. Checked on a local production build.

- **Features named on the landing page.** Done 2026-12-11: the band
  (web/src/lib/built-with.ts) and the feature grid name only what is
  built, for every kind of organisation. Payments are named but stay off
  in deployed environments until #123: turn them on, or take them out,
  before the site is promoted.

- **Legal pages.** /privacy, /terms, /dpa, /acceptable-use, /cookies and
  /subprocessors (web/src/content/legal) are drafts written from what Writ
  does today. Before they are relied on:
  - fill in every fact in web/src/content/legal/facts.ts (legal name,
    address, contact emails, governing province, website and waitlist
    hosts and locations); until then the pages show highlighted blanks;
  - have a lawyer review both languages, especially the terms, the data
    processing addendum, and the commitments on retention (24 months
    after launch), breach notice (72 hours) and deletion (90 days);
  - name a privacy officer.

- **API key usage rows.** Done 2026-12-11: `purge retention` deletes
  `api_key_uses` rows older than a year (`apikeys.UsesKept`). See
  decision 0056.

- **Webhooks: key and egress.** Before webhooks work in a deployed
  environment:
  - Set Terraform's `webhooks_enabled` and fill `WEBHOOK_SECRET_KEY`
    (runbooks/staging.md, "Turning on Meta and webhooks"; the secret and
    its wiring are in Terraform since 2026-12-11, plan-tested only).
  - Check that the worker's tasks can reach the internet on 443 through
    the NAT (the tasks' security group allows it; check it for real).
  - Decide whether an endpoint that fails for days should be paused
    automatically, and its owner emailed.

  See decision 0059.

- **Own mailboxes: key, egress and CASL.** Before team members can send
  invitations from their own mailboxes in a deployed environment:
  - Set Terraform's `own_mailboxes_enabled` and fill
    `MAILBOX_SECRET_KEY` (runbooks/staging.md, "Turning on own
    mailboxes"; plan-tested only).
  - Check that the tasks reach a real provider on 587 and 465 through the
    NAT, by connecting a Gmail and a Microsoft 365 test mailbox.
  - A lawyer to confirm that one-to-one email from a staff member's
    mailbox needs no unsubscribe link under CASL, and that one may go to
    a person who opted out of email when it is about their own matter
    (the form warns but sends).
  - Send a one-to-one email through a real Gmail mailbox and check it
    arrives, threads and shows the sender's name as expected.

  See decision 0086.

- **Mailchimp import: a real export and the consent evidence.** Before
  offices and groups switch from Mailchimp:
  - Make a test audience of fictional contacts in Mailchimp: someone in
    each kind, with tags, an address, and someone who unsubscribed.
    Export it and import the ZIP on staging. Check the column names,
    the time format, how TAGS and Address are written, and the ZIP's
    file names and folders, against what the import expects (decision
    0092, "What Mailchimp gives"); fix any that differ.
  - A lawyer to confirm that Mailchimp's opt-in record (its times,
    without the IP addresses) is enough evidence of express consent
    under CASL, and that opting out people already known as of the
    import is right.

  See decision 0092.

- **Sending domains: tags, permission and a real domain.** Before
  workspaces send from their own domains in a deployed environment:
  - Tag Writ's own SES identities `writ-environment = platform`, then
    set Terraform's `mail.workspace_domains` (runbooks/staging.md,
    "Workspaces' sending domains"; plan-tested only).
  - Check that SES lets the worker's role make a tagged identity, and
    refuses it re-tagging one another environment made (the tag-scoped
    policy has not run against real IAM).
  - Check with a real domain: verified, a mailing that passes DKIM and
    DMARC from it, broken when a DKIM record goes, removed.
  - Decide whether a platform admin may release a domain one workspace
    holds for another, and how the first is told (decision 0091).

  See decision 0091.

- **Public API changes.** The reference at /v1/openapi.json follows every
  release. Before integrations depend on it, decide how changes to the
  operations marked `x-writ-api-key: true` are announced, and that none is
  removed or changed incompatibly within /v1. See decision 0060.
