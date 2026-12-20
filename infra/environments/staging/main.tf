# Staging. Everything is defined in modules/environment; this file only
# chooses the values. Production will be a sibling directory doing the
# same with its own values and state.

module "staging" {
  source = "../../modules/environment"

  environment = "staging"
  vpc_cidr    = "10.20.0.0/16"

  domain_name     = var.domain_name
  route53_zone_id = var.route53_zone_id

  # The latest 18.x RDS offered in ca-central-1 on 2026-12-13.
  db_engine_version = "18.7"

  db_roles_script = file("${path.module}/../../../api/db/initdb/01-roles.sh")

  # The identity provider is staging's own Zitadel at
  # auth.staging.<base_domain> (decision 0033); the API's issuer comes
  # from it. The audience is the project made in it after its first start
  # (docs/runbooks/zitadel.md).
  zitadel_enabled       = true
  zitadel_base_domain   = var.base_domain
  zitadel_desired_count = var.zitadel_desired_count
  # Staging's firewall counts, so the body rules look at sign-ins too: what
  # they would block is reviewed before production blocks (decision 0033).
  zitadel_waf_body_rules = "inspect"
  oidc_audience          = var.oidc_audience

  github_repository = "Writ-HQ/writ"
  # The repository uses immutable subject claims, so its tokens name it by
  # its owner's and its own ids: a renamed or re-created repository with
  # the same name cannot deploy.
  github_subject_repository = "Writ-HQ@355745742/writ@1455123194"

  api_desired_count = var.api_desired_count
  # The web app runs beside the API once web_url is set: at its own host,
  # such as app.staging.<base_domain> (decision 0081).
  web_enabled        = var.web_url != null
  web_oidc_client_id = var.web_oidc_client_id
  # The web app's address may be outside staging's Route 53 zone (such as
  # www.<base_domain>, whose DNS is elsewhere), with earlier addresses
  # sent to it (decision 0083).
  web_dns_external   = var.web_dns_external
  web_redirect_hosts = var.web_redirect_hosts
  # Outside staging's zone, such as the bare <base_domain>.
  web_redirect_hosts_external = var.web_redirect_hosts_external

  # The worker runs imports, exports, email and posts. Like the API, it
  # waits for the first image: 0 tasks, and no purge, until one exists.
  worker_enabled         = true
  worker_desired_count   = var.api_desired_count
  purge_schedule_enabled = var.api_desired_count > 0

  # The web app's origin, once it is deployed (decision 0023).
  web_url = var.web_url

  # Rate limiting (decision 0021): off in staging to save about 13 USD a
  # month while only the team uses it; the API runs without rate limits,
  # as it does without REDIS_URL. Turn it on (one cache.t4g.micro node)
  # before the pilot's first office signs in (docs/runbooks/pilot.md).
  redis_enabled = false

  # Error reporting (decision 0040): off until a person has chosen the
  # host (docs/before-launch.md).
  sentry_enabled = false

  # The firewall starts by only counting what it would block. Read its log
  # (output waf) with real traffic, then set "block" (see the runbook).
  waf_mode = "count"

  # Amazon SES, once set up by hand (docs/decisions/0028-ses.md). It
  # takes effect for sending when the worker is on.
  mail = var.mail

  # Email forwarded to cases, once the domain is verified in SES
  # (docs/decisions/0037-case-email.md). Needs the worker.
  inbound = var.inbound

  # Meta's Graph API for the inbox and posts, and outgoing webhooks, once
  # their secrets are set (docs/runbooks/pilot.md). Off until then.
  meta             = var.meta
  webhooks_enabled = var.webhooks_enabled

  # The AI assistants (decision 0094), once Bedrock is set up
  # (docs/before-launch.md). Off until then.
  assist_enabled = var.assist_enabled

  # Team members' own mailboxes, once MAILBOX_SECRET_KEY is set
  # (decision 0086). Off until then.
  own_mailboxes_enabled = var.own_mailboxes_enabled

  # The map's basemap, once a person uploads it (docs/runbooks/geodata.md).
  map_tiles_enabled = var.map_tiles_enabled

  own_sign_in_enabled   = var.own_sign_in_enabled
  signin_passkey_domain = var.signin_passkey_domain

  # The web app's server reports its errors to the API once the key is
  # set (decision 0080). The API's and the worker's are kept without it.
  error_reports_enabled = var.error_reports_enabled

  budget_alert_emails = var.budget_alert_emails
  # Low enough to hear early of anything left running by mistake.
  budget_alert_thresholds_usd = [20, 40, 60]

  # --- Cost (issue #81; docs/decisions/0003, Update) ---------------------
  # Production keeps the module's defaults: NAT gateways, x86, on-demand
  # Fargate, always on.

  # One fck-nat t4g.nano instead of the NAT gateway.
  nat_instance = true

  # Graviton tasks. The deploy workflow builds the image for the
  # architecture the task definitions ask for.
  cpu_architecture = "ARM64"

  # The worker may be stopped by AWS with two minutes' warning; it drains
  # within 60 seconds and River retries what it did not finish.
  worker_spot = true

  # Always on (decision 0082): the team uses staging at any hour, from more
  # than one time zone. Working hours (weekdays 08:00 to 20:00 Toronto,
  # modules/environment/office_hours.tf) can come back by setting
  # office_hours = { timezone = "America/Toronto", start_hour = 8,
  # stop_hour = 20 } with backup and maintenance windows inside them
  # (runbooks/staging.md, "Working hours").
  office_hours = null
}

# Decision 0083: the web app's resources are keyed by host now. Its first
# address, app.staging.writhq.ca, keeps its certificate and DNS records.
moved {
  from = module.staging.aws_acm_certificate.web[0]
  to   = module.staging.aws_acm_certificate.web["app.staging.writhq.ca"]
}
moved {
  from = module.staging.aws_acm_certificate_validation.web[0]
  to   = module.staging.aws_acm_certificate_validation.web["app.staging.writhq.ca"]
}
moved {
  from = module.staging.aws_lb_listener_certificate.web[0]
  to   = module.staging.aws_lb_listener_certificate.web["app.staging.writhq.ca"]
}
moved {
  from = module.staging.aws_route53_record.web[0]
  to   = module.staging.aws_route53_record.web["app.staging.writhq.ca"]
}
