# Variables for the environment's own Zitadel (zitadel*.tf, decision
# 0033). Off by default; staging and production turn it on. The defaults
# are staging's sizes; production raises the database and the task count.

variable "zitadel_enabled" {
  description = "Run Zitadel, the identity provider, in this environment (decision 0033). The API then trusts it as its issuer."
  type        = bool
  default     = false
}

variable "zitadel_base_domain" {
  description = <<-EOT
    The domain Zitadel's host name is made from, such as example.ca:
    auth.<domain> in production and auth.<environment>.<domain> elsewhere.
    The host name becomes the issuer of every token and is fixed when
    Zitadel's setup first runs: choose it before the first apply.
  EOT
  type        = string
  default     = null

  validation {
    condition     = var.zitadel_base_domain == null || can(regex("^([a-z0-9]([a-z0-9-]*[a-z0-9])?\\.)+[a-z]{2,}$", var.zitadel_base_domain))
    error_message = "zitadel_base_domain must be a lowercase domain name, such as example.ca."
  }

  validation {
    condition     = !var.zitadel_enabled || var.zitadel_base_domain != null
    error_message = "zitadel_enabled needs zitadel_base_domain."
  }
}

variable "zitadel_route53_zone_id" {
  description = "Route 53 hosted zone for Zitadel's host name. Null uses route53_zone_id; when both are null, the records are outputs to add by hand."
  type        = string
  default     = null
}

variable "zitadel_version" {
  description = "Zitadel release, the same for the API and the login UI. Keep it, and zitadel_image_digests, equal to infra/zitadel/release.json, which the upgrade workflow reads (a plan test checks)."
  type        = string
  default     = "v4.21.0"

  validation {
    condition     = can(regex("^v[0-9]+\\.[0-9]+\\.[0-9]+$", var.zitadel_version))
    error_message = "zitadel_version must be a release tag such as v4.21.0."
  }
}

variable "zitadel_image_digests" {
  description = "Digests of the upstream multi-architecture images (ghcr.io/zitadel/zitadel and zitadel-login) for zitadel_version. Writ's images in ECR are built from exactly these."
  type = object({
    zitadel = string
    login   = string
  })
  default = {
    zitadel = "sha256:07029b6b0690a089f4f518f6c0ef8a9b9ec30045a2514af139de4170e7b933c4"
    login   = "sha256:1a549d603810df9086c54b95c30f2d1a9e38f7e85a8dc30aa650f18eb5dcf24c"
  }

  validation {
    condition     = alltrue([for d in values(var.zitadel_image_digests) : can(regex("^sha256:[0-9a-f]{64}$", d))])
    error_message = "zitadel_image_digests must be sha256 digests."
  }
}

variable "zitadel_desired_count" {
  description = "Zitadel tasks (each runs the API and the login UI). 0 for the first apply, before the images exist and setup has run; 2 in production, in two zones."
  type        = number
  default     = 1
}

variable "zitadel_cpu" {
  description = "Fargate CPU units for a Zitadel task, shared by its two containers. Password hashing is the heavy part."
  type        = number
  default     = 512
}

variable "zitadel_memory" {
  description = "Fargate memory in MiB for a Zitadel task, shared by its two containers. Fargate allows 1024-4096 with 512 CPU and 2048-8192 with 1024, in steps of 1024."
  type        = number
  default     = 2048

  validation {
    condition = (
      var.zitadel_memory % 1024 == 0 &&
      var.zitadel_memory >= (var.zitadel_cpu <= 512 ? 1024 : 2 * var.zitadel_cpu) &&
      var.zitadel_memory <= 8 * var.zitadel_cpu
    )
    error_message = "zitadel_memory must be a size Fargate offers for zitadel_cpu: a multiple of 1024 MiB, from 1024 (2048 at 1024 CPU and up) to 8 times the CPU units."
  }
}

variable "zitadel_db_instance_class" {
  description = "RDS instance class of Zitadel's own database: db.t4g.micro in staging, db.t4g.small in production."
  type        = string
  default     = "db.t4g.micro"
}

variable "zitadel_db_allocated_storage_gb" {
  type    = number
  default = 20
}

variable "zitadel_db_multi_az" {
  description = "A standby of Zitadel's database in a second zone (production)."
  type        = bool
  default     = false
}

variable "zitadel_db_backup_retention_days" {
  description = "Days of point-in-time recovery for Zitadel's database: 7 in staging, 30 in production. Backups stay in ca-central-1."
  type        = number
  default     = 7

  validation {
    condition     = var.zitadel_db_backup_retention_days >= 7 && var.zitadel_db_backup_retention_days <= 35
    error_message = "zitadel_db_backup_retention_days must be 7 to 35."
  }
}

variable "zitadel_credentials_version" {
  description = "Raise by one to generate new values for the zitadel role's password, the first administrator's password and the login cookie secret; then run the bootstrap task and redeploy (docs/runbooks/zitadel.md). Never touches the masterkey."
  type        = number
  default     = 1
}

variable "zitadel_login_client_pat_expiration" {
  description = "When the login UI's access token, made by the first setup, expires (RFC 3339, UTC). Read only by that first setup; set a reminder to rotate it before then."
  type        = string
  default     = "2027-12-31T00:00:00Z"

  validation {
    condition     = can(regex("^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$", var.zitadel_login_client_pat_expiration))
    error_message = "zitadel_login_client_pat_expiration must look like 2027-12-31T00:00:00Z."
  }
}

variable "zitadel_mail_from" {
  description = "Sender of Zitadel's own email (verification, password reset), on a domain verified in SES. Null means no-reply@<zitadel_base_domain>. Typed into Zitadel's SMTP settings (docs/runbooks/zitadel.md)."
  type        = string
  default     = null
}

variable "zitadel_mail_from_name" {
  description = "The name shown as the sender of Zitadel's email."
  type        = string
  default     = "Writ"
}

variable "aws_cli_image" {
  description = "Image with the AWS CLI. Zitadel's setup task uses it to put the login UI's token in Secrets Manager."
  type        = string
  default     = "public.ecr.aws/aws-cli/aws-cli:2.43.2"
}

# --- Firewall ----------------------------------------------------------------

variable "zitadel_waf_body_rules" {
  description = <<-EOT
    How the firewall's body-inspecting rule groups (core rule set and SQL
    injection) treat Zitadel's host. skip: they leave it alone; IP
    reputation, known bad inputs and the rate rules still apply. inspect:
    they treat it like the rest. Staging inspects in count mode to learn
    what they would block in sign-ins; production skips until that has
    been reviewed (decision 0033), so a false positive cannot lock people
    out.
  EOT
  type        = string
  default     = "skip"

  validation {
    condition     = contains(["skip", "inspect"], var.zitadel_waf_body_rules)
    error_message = "zitadel_waf_body_rules must be skip or inspect."
  }
}

variable "zitadel_waf_rate_limit" {
  description = "POSTs to Zitadel's token endpoint and login UI one client address may make in five minutes. Tighter than waf_rate_limit: Zitadel's own defence against guessing is only a delay. The environment's NAT addresses (the web app's server refreshing tokens) are not counted."
  type        = number
  default     = 300

  validation {
    condition     = var.zitadel_waf_rate_limit >= 100
    error_message = "zitadel_waf_rate_limit must be at least 100, WAF's minimum."
  }
}

# --- Alarms --------------------------------------------------------------------

variable "zitadel_alarm_db_connections" {
  description = "Connections to Zitadel's database that raise the alarm. Each task opens at most 10 (Zitadel's default)."
  type        = number
  default     = 60
}

variable "zitadel_error_alarm_threshold" {
  description = "ERROR lines in Zitadel's log in a quarter of an hour that raise the alarm."
  type        = number
  default     = 5
}
