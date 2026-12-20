# Production (decision 0085). Everything is defined in modules/environment;
# this file only chooses the values. It shares the AWS account with
# staging: every name carries "production", its network is its own
# (10.30.0.0/16 beside staging's 10.20.0.0/16), and its state is
# production/terraform.tfstate in the same bucket.
#
# Production starts at pilot size; high_availability = true grows it to
# two tasks, a NAT gateway per zone and multi-zone databases, with no
# rebuild.

locals {
  ha = var.high_availability
}

module "production" {
  source = "../../modules/environment"

  environment = "production"
  vpc_cidr    = "10.30.0.0/16"

  domain_name     = var.domain_name
  route53_zone_id = var.route53_zone_id

  # The same PostgreSQL as staging, which runs it first.
  db_engine_version = "18.7"
  db_roles_script   = file("${path.module}/../../../api/db/initdb/01-roles.sh")

  # Real data: a little more room, a month of backups, never deleted by
  # Terraform without a final snapshot (deletion_protection's default).
  db_instance_class        = "db.t4g.small"
  db_multi_az              = local.ha
  db_backup_retention_days = 30
  # Night in Canada (UTC): 03:00-04:00 Toronto daily, Sunday 04:30.
  db_backup_window      = "07:00-08:00"
  db_maintenance_window = "sun:08:30-sun:09:30"
  log_retention_days    = 90

  # Production's own Zitadel at auth.<base_domain> (decision 0033), with
  # its own users: staging's are never copied here.
  zitadel_enabled                  = true
  zitadel_base_domain              = var.base_domain
  zitadel_desired_count            = local.ha ? max(var.zitadel_desired_count, 2) : var.zitadel_desired_count
  zitadel_db_multi_az              = local.ha
  zitadel_db_backup_retention_days = 30
  oidc_audience                    = var.oidc_audience
  zitadel_mail_from                = var.zitadel_mail_from

  # Only jobs in the GitHub environment "production" may deploy: its
  # required reviewers approve each release (decision 0085). Staging made
  # the account's GitHub OIDC provider; production reuses it.
  github_repository           = "Writ-HQ/writ"
  github_subject_repository   = "Writ-HQ@355745742/writ@1455123194"
  deploy_branch               = null
  deploy_github_environment   = "production"
  create_github_oidc_provider = false

  api_desired_count = local.ha ? max(var.api_desired_count, 2) : var.api_desired_count
  web_enabled       = var.web_url != null
  web_desired_count = local.ha ? 2 : 1
  # www.<base_domain>, with the bare domain sent there.
  web_url            = var.web_url
  web_oidc_client_id = var.web_oidc_client_id
  web_dns_external   = var.web_dns_external
  web_redirect_hosts = var.web_redirect_hosts

  worker_enabled         = true
  worker_desired_count   = var.api_desired_count > 0 ? 1 : 0
  purge_schedule_enabled = var.api_desired_count > 0

  # Rate limiting (decision 0021) is on before anyone outside the team
  # signs up.
  redis_enabled = true

  sentry_enabled = false

  # Blocks, unlike staging's, which counts: what staging's log showed is
  # reviewed before launch (docs/before-launch.md).
  waf_mode = "block"

  mail             = var.mail
  inbound          = var.inbound
  meta             = var.meta
  webhooks_enabled = var.webhooks_enabled

  # The AI assistants (decision 0094), once Bedrock is set up
  # (docs/before-launch.md). Off until then.
  assist_enabled = var.assist_enabled

  # Team members' own mailboxes, once MAILBOX_SECRET_KEY is set
  # (decision 0086). Off until then.
  own_mailboxes_enabled = var.own_mailboxes_enabled

  map_tiles_enabled = var.map_tiles_enabled

  own_sign_in_enabled   = var.own_sign_in_enabled
  signin_passkey_domain = var.signin_passkey_domain

  error_reports_enabled = var.error_reports_enabled

  alarm_emails        = var.alarm_emails
  budget_alert_emails = var.budget_alert_emails
  # Production's own spend only: staging shares the account. Needs the
  # "environment" cost allocation tag active in Billing (runbook).
  budget_filter_by_environment_tag = true
  budget_alert_thresholds_usd      = [150, 250, 350]

  # Production keeps the module's defaults for cost: NAT gateways (one
  # until high_availability), x86 until staging has run on Graviton for a
  # few weeks (docs/before-launch.md), on-demand Fargate, always on.
  single_nat_gateway = !local.ha
  office_hours       = null
}
