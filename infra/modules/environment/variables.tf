variable "project" {
  type    = string
  default = "writ"
}

variable "environment" {
  description = "Environment name, for example staging or production. Part of every resource name."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9]{1,14}$", var.environment))
    error_message = "environment must be 2 to 15 lowercase letters or digits, starting with a letter."
  }
}

# --- Network ---------------------------------------------------------------

variable "vpc_cidr" {
  type = string
}

variable "single_nat_gateway" {
  description = "One NAT gateway instead of one per zone. Set false for production."
  type        = bool
  default     = true
}

# --- Domain ----------------------------------------------------------------

variable "domain_name" {
  description = "Host name the load balancer serves, for example api.staging.example.ca."
  type        = string
}

variable "route53_zone_id" {
  description = "Route 53 hosted zone for domain_name. Null when DNS is hosted elsewhere and the records are added by hand."
  type        = string
  default     = null
}

# --- Database --------------------------------------------------------------

variable "db_engine_version" {
  description = "PostgreSQL version for RDS."
  type        = string
}

variable "db_instance_class" {
  type    = string
  default = "db.t4g.micro"
}

variable "db_allocated_storage_gb" {
  type    = number
  default = 20
}

variable "db_multi_az" {
  type    = bool
  default = false
}

variable "db_backup_retention_days" {
  type    = number
  default = 7
}

variable "db_credentials_version" {
  description = "Raise by one to generate new passwords for writ_owner and writ_app. Follow the rotation steps in the runbook."
  type        = number
  default     = 1
}

variable "db_roles_script" {
  description = "Contents of api/db/initdb/01-roles.sh, the script that creates the database roles."
  type        = string
}

variable "postgres_client_image" {
  description = "Image with psql, used by the role bootstrap task. Keep the major version in step with the database."
  type        = string
  default     = "public.ecr.aws/docker/library/postgres:18-alpine"
}

variable "deletion_protection" {
  description = "Protect the database and the load balancer from deletion."
  type        = bool
  default     = true
}

# --- Identity provider -----------------------------------------------------

variable "oidc_issuer" {
  description = "Issuer URL of an identity provider outside this environment, for example https://auth.example.ca. The API accepts only tokens from it. Null when zitadel_enabled: the issuer is then the environment's own Zitadel."
  type        = string
  default     = null

  validation {
    condition     = var.oidc_issuer == null || startswith(coalesce(var.oidc_issuer, "-"), "https://")
    error_message = "oidc_issuer must be an https URL."
  }

  validation {
    condition     = (var.oidc_issuer == null) == var.zitadel_enabled
    error_message = "Give oidc_issuer, or turn on zitadel_enabled, which sets the issuer to the environment's own Zitadel; not both."
  }
}

variable "oidc_audience" {
  description = "Audience the API requires in access tokens: the Zitadel project ID or the application's client ID."
  type        = string
}

# --- Workloads -------------------------------------------------------------

variable "initial_image_tag" {
  description = "Image tag in the task definitions Terraform registers. The deploy workflow replaces it with the commit being deployed."
  type        = string
  default     = "bootstrap"
}

variable "log_level" {
  type    = string
  default = "info"
}

variable "log_retention_days" {
  type    = number
  default = 30
}

variable "container_insights" {
  description = "ECS Container Insights. Adds CloudWatch cost."
  type        = bool
  default     = false
}

variable "ecr_images_to_keep" {
  type    = number
  default = 30
}

variable "api_desired_count" {
  description = "Number of API tasks. Set 0 for the very first apply, before any image exists."
  type        = number
  default     = 1
}

variable "api_cpu" {
  type    = number
  default = 256
}

variable "api_memory" {
  type    = number
  default = 512
}

variable "web_enabled" {
  description = "Run the web service. While false, all traffic goes to the API."
  type        = bool
  default     = false
}

variable "web_dns_external" {
  description = "Whether web_url's host has its DNS outside Route 53 (such as www.<domain> at another provider). Terraform then makes no records for it: a person adds the ones in output web.dns, and the first apply waits for the certificate's (decision 0083)."
  type        = bool
  default     = false
}

variable "web_redirect_hosts" {
  description = "Other hosts, in route53_zone_id, that send visitors to web_url with a 301 (path and query kept), such as the web app's earlier address. Each gets its own certificate and DNS record."
  type        = list(string)
  default     = []

  validation {
    condition     = alltrue([for h in var.web_redirect_hosts : can(regex("^[a-z0-9.-]+$", h))])
    error_message = "web_redirect_hosts are host names, without a scheme or path."
  }
}

variable "web_redirect_hosts_external" {
  description = "Other hosts that send visitors to web_url like web_redirect_hosts, but whose DNS is outside route53_zone_id (such as the bare <base_domain> beside staging's zone). Each gets its own certificate; a person adds the records in output web.redirect_dns, and the apply waits for the certificate's."
  type        = list(string)
  default     = []

  validation {
    condition     = alltrue([for h in var.web_redirect_hosts_external : can(regex("^[a-z0-9.-]+$", h))])
    error_message = "web_redirect_hosts_external are host names, without a scheme or path."
  }
}

variable "web_oidc_client_id" {
  description = "The client ID of the web application in the environment's Zitadel (PKCE, no secret): the web app's OIDC_CLIENT_ID. Not secret. Null leaves the web app's sign-in unconfigured."
  type        = string
  default     = null
}

variable "web_desired_count" {
  type    = number
  default = 1
}

variable "web_cpu" {
  type    = number
  default = 256
}

variable "web_memory" {
  type    = number
  default = 512
}

variable "web_health_check_path" {
  type    = string
  default = "/"
}

variable "worker_enabled" {
  description = "Run the background worker service."
  type        = bool
  default     = false
}

variable "worker_desired_count" {
  type    = number
  default = 1
}

variable "worker_cpu" {
  type    = number
  default = 256
}

variable "worker_memory" {
  type    = number
  default = 512
}

variable "worker_error_alarm_threshold" {
  description = "Jobs failed for good, or worker errors, in a quarter of an hour that raise the alarm."
  type        = number
  default     = 3
}

# --- Public pages (decision 0023) --------------------------------------------

variable "web_url" {
  description = <<-EOT
    The web app's origin, such as https://app.staging.example.ca. The API
    allows it (CORS) so that the public signup, confirmation and
    unsubscribe pages can call it from the browser, and the worker puts it
    in links. Null while the web app is not deployed. The web app itself is
    built with NEXT_PUBLIC_API_URL set to the output public_api_url.
  EOT
  type        = string
  default     = null

  validation {
    condition     = var.web_url == null || can(regex("^https://[a-z0-9.-]+(:[0-9]+)?$", var.web_url))
    error_message = "web_url must be an https origin, with no path or trailing slash."
  }
}

# --- Error reporting (decision 0040) -----------------------------------------

variable "sentry_enabled" {
  description = "Create the SENTRY_DSN secret and give it to the API, the worker and the web app. A person sets its value before deploying; without it nothing is reported."
  type        = bool
  default     = false
}

# --- Meta and outgoing webhooks (decisions 0029, 0059) ----------------------

variable "meta" {
  description = "Meta's Graph API for the inbox and posts: the app's id, and optionally the Graph API version (the API's default without one); instagram = false offers only Facebook Pages in the web app, while Meta has approved nothing more (decision 0099). Null to leave it off. A person sets the three secrets it creates before deploying (docs/runbooks/pilot.md)."
  type = object({
    app_id        = string
    graph_version = optional(string)
    instagram     = optional(bool, true)
  })
  default = null

  validation {
    condition     = var.meta == null || can(regex("^[0-9]{5,20}$", var.meta.app_id))
    error_message = "meta.app_id must be a Meta app id (a number)."
  }
  validation {
    condition     = var.meta == null || try(var.meta.graph_version == null || can(regex("^v[0-9]+\\.[0-9]+$", var.meta.graph_version)), false)
    error_message = "meta.graph_version must look like v27.0."
  }
}

variable "webhooks_enabled" {
  description = "Create the WEBHOOK_SECRET_KEY secret and give it to the API and the worker, so workspaces can add outgoing webhooks. A person sets its value before deploying."
  type        = bool
  default     = false
}

variable "assist_enabled" {
  description = "Turn on the AI assistants (decision 0094): ASSIST_MODEL=bedrock for the API and the worker, and let the worker call Claude through Bedrock's Canada inference profiles. Each workspace still turns each assistant on. A person sets Bedrock's data retention to none first."
  type        = bool
  default     = false
}

variable "assist_monthly_tokens" {
  description = "Each workspace's AI allowance a month, in tokens (input and output together)."
  type        = number
  default     = 20000000
  validation {
    condition     = var.assist_monthly_tokens >= 1 && floor(var.assist_monthly_tokens) == var.assist_monthly_tokens
    error_message = "assist_monthly_tokens must be a whole number, 1 or more."
  }
}

variable "own_mailboxes_enabled" {
  description = "Create the MAILBOX_SECRET_KEY secret, give it to the API and the worker, and let the tasks reach mail servers on 465 and 587, so team members can send invitations from their own mailboxes (decision 0086). A person sets its value before deploying."
  type        = bool
  default     = false
}

variable "map_tiles_enabled" {
  description = "Create the private bucket for the map's basemap (decision 0075) and let the API read it. A person uploads basemap.pmtiles to it (runbooks/geodata.md)."
  type        = bool
  default     = false
}

variable "own_sign_in_enabled" {
  description = "Create the SIGNIN_* secrets and give them to the API (and SIGNIN_CLIENT_KEY to the web app), turning on Writ's own sign-in pages (decision 0069). Needs web_url. A person sets the values before deploying."
  type        = bool
  default     = false
}

variable "error_reports_enabled" {
  description = "Create ERROR_REPORT_KEY and give it to the API and the web app, so the web app's server reports its errors to Writ's own error tracking (decision 0080). A person sets the value before deploying."
  type        = bool
  default     = false
}

variable "signin_passkey_domain" {
  description = "The WebAuthn domain passkeys are made for (SIGNIN_PASSKEY_DOMAIN); null uses web_url's host. Choose it once: passkeys made for one domain work only there."
  type        = string
  default     = null

  validation {
    condition     = var.signin_passkey_domain == null || can(regex("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$", var.signin_passkey_domain))
    error_message = "signin_passkey_domain must be a host name, such as app.example.org."
  }
}

# --- Redis (decision 0021) ---------------------------------------------------

variable "redis_enabled" {
  description = "Run Redis (ElastiCache for Valkey) and give the API REDIS_URL. Without it nothing is rate limited."
  type        = bool
  default     = true
}

variable "redis_engine_version" {
  description = "Valkey version. The major version picks the default parameter group."
  type        = string
  default     = "8.0"
}

variable "redis_node_type" {
  type    = string
  default = "cache.t4g.micro"
}

variable "redis_credentials_version" {
  description = "Raise by one to generate a new Redis password and write the URL secret again; then deploy the API."
  type        = number
  default     = 1
}

# --- Daily purge (decision 0021) ---------------------------------------------

variable "purge_schedule" {
  description = "When `purge retention` runs, as an EventBridge Scheduler expression on purge_timezone's clock. Ignored with office_hours, which runs it at start_hour:30 on weekdays."
  type        = string
  default     = "cron(30 3 * * ? *)"
}

variable "purge_timezone" {
  type    = string
  default = "America/Toronto"
}

variable "purge_schedule_enabled" {
  description = "False pauses the daily purge, for example before the first image exists."
  type        = bool
  default     = true
}

# --- Alarms ------------------------------------------------------------------

variable "alarm_emails" {
  description = "Addresses that receive alarms (failed purges, failed jobs). Empty sends them to budget_alert_emails."
  type        = list(string)
  default     = []
}

# --- Mail (decision 0028) ---------------------------------------------------

variable "mail" {
  description = <<-EOT
    Email through Amazon SES, set up by hand first (docs/decisions/0028-ses.md).
    Null leaves sending off: mailings can be written but not sent.
    from: the platform's sending address (MAIL_FROM), on the verified identity.
    identity: the verified SES domain identity, such as mail.example.ca.
    configuration_set, events_topic_arn, events_queue_url, events_queue_arn:
    the configuration set every message uses, the SNS topic it publishes
    bounces and complaints to, and the SQS queue subscribed to that topic.
    track_clicks: count clicks on the links in mailings (decision 0044).
    Off by default; turn it on only with the configuration set reporting
    Click events and the privacy policy saying so. Opens are never counted.
    workspace_domains: let workspaces send from their own domains (decision
    0091): the worker makes SES identities tagged with this environment.
    Off by default; first tag Writ's own identities writ-environment =
    platform (docs/runbooks/staging.md, "Workspaces' sending domains").
  EOT
  type = object({
    from              = string
    identity          = string
    configuration_set = string
    events_topic_arn  = string
    events_queue_url  = string
    events_queue_arn  = string
    track_clicks      = optional(bool, false)
    workspace_domains = optional(bool, false)
  })
  default = null

  validation {
    condition = var.mail == null || (
      endswith(lower(try(var.mail.from, "")), "@${lower(try(var.mail.identity, ""))}") &&
      can(regex("^arn:aws:sns:ca-[a-z]+-[0-9]:[0-9]{12}:", try(var.mail.events_topic_arn, ""))) &&
      can(regex("^https://sqs\\.ca-[a-z]+-[0-9]\\.amazonaws\\.com/[0-9]{12}/", try(var.mail.events_queue_url, ""))) &&
      can(regex("^arn:aws:sqs:ca-[a-z]+-[0-9]:[0-9]{12}:", try(var.mail.events_queue_arn, "")))
    )
    error_message = "mail.from must be on mail.identity, and the topic and queue must be in a Canadian region."
  }

  validation {
    condition     = var.mail == null || var.web_url != null
    error_message = "mail needs web_url: every message links to the web app's unsubscribe page."
  }
}

variable "inbound" {
  description = <<-EOT
    Email forwarded to cases through Amazon SES receiving (docs/decisions/0037-case-email.md).
    Null leaves it off: there is no forwarding address.
    domain: the receiving domain, such as cases.staging.example.ca; a person
    verifies it in SES, points its MX record at SES and activates the rule set.
  EOT
  type = object({
    domain = string
  })
  default = null

  validation {
    condition     = var.inbound == null || can(regex("^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z]{2,63}$", try(var.inbound.domain, "")))
    error_message = "inbound.domain must be a lower-case domain such as cases.example.ca."
  }

  validation {
    condition     = var.inbound == null || var.worker_enabled
    error_message = "inbound needs the worker: it takes the mail in."
  }
}

# --- Deploys ---------------------------------------------------------------

variable "github_repository" {
  description = "owner/name of the GitHub repository that deploys to this environment."
  type        = string
}

variable "github_subject_repository" {
  description = "The repository as GitHub's tokens name it, if not github_repository: owner@<id>/name@<id> with immutable subject claims (modules/github-deploy)."
  type        = string
  default     = null
}

variable "deploy_branch" {
  description = "The branch whose jobs may deploy without a GitHub environment. Null: only deploy_github_environment."
  type        = string
  default     = "main"
}

variable "deploy_github_environment" {
  description = "The GitHub environment whose jobs may deploy (decision 0085), such as staging, or production with required reviewers."
  type        = string
  default     = null
}

variable "create_github_oidc_provider" {
  description = "False when another environment in the same AWS account already created the GitHub OIDC provider."
  type        = bool
  default     = true
}

# --- Budget ----------------------------------------------------------------

variable "budget_alert_emails" {
  description = "Addresses that receive budget alerts."
  type        = list(string)

  validation {
    condition     = length(var.budget_alert_emails) > 0
    error_message = "Give at least one address for budget alerts."
  }
}

variable "budget_alert_thresholds_usd" {
  description = "Actual monthly spend, in US dollars, at which to send an alert."
  type        = list(number)
  default     = [50, 100, 150]
}

variable "budget_filter_by_environment_tag" {
  description = "Count only resources tagged with this environment. Requires the cost allocation tag to be activated first."
  type        = bool
  default     = false
}

variable "files_export_expiry_days" {
  description = "Days after which the bucket removes an export file the application did not (decision 0032). Exports can be downloaded for one day."
  type        = number
  default     = 2

  validation {
    condition     = var.files_export_expiry_days >= 2 && var.files_export_expiry_days <= 7
    error_message = "files_export_expiry_days must be 2 to 7: longer than an export's day, not much longer."
  }
}

variable "files_import_expiry_days" {
  description = "Days after which the bucket removes an import file the application did not (decision 0032). The retention purge clears imports 30 days after they last changed."
  type        = number
  default     = 45

  validation {
    condition     = var.files_import_expiry_days >= 31 && var.files_import_expiry_days <= 90
    error_message = "files_import_expiry_days must be 31 to 90: longer than the 30-day retention period."
  }
}
