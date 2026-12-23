variable "domain_name" {
  description = "Host name for production, for example api.example.ca."
  type        = string
}

variable "route53_zone_id" {
  description = "Route 53 hosted zone of the base domain (writhq.ca), holding api., auth. and www. (decision 0085)."
  type        = string
  default     = null
}

variable "budget_alert_emails" {
  description = "Addresses that receive production's budget alerts (150, 250 and 350 USD)."
  type        = list(string)
}

variable "api_desired_count" {
  description = "Set to 0 for the first apply, before any image has been pushed."
  type        = number
  default     = 1
}

variable "base_domain" {
  description = "Writ's domain, such as example.ca. Production's Zitadel is at auth.<base_domain>; the name is fixed when its setup first runs."
  type        = string
}

variable "zitadel_desired_count" {
  description = "Zitadel tasks. Set to 0 for the first apply, until the masterkey is in place, the images are built and setup has run (docs/runbooks/zitadel.md)."
  type        = number
  default     = 1
}

variable "mail" {
  description = "Amazon SES settings (see modules/environment), or null to leave sending off."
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
}

variable "inbound" {
  description = "Email forwarded to cases through SES receiving (see modules/environment), or null to leave it off."
  type = object({
    domain = string
  })
  default = null
}

variable "web_url" {
  description = "The web app's origin, such as https://www.example.ca, or null while it is not deployed. Required with mail."
  type        = string
  default     = null
}

variable "web_dns_external" {
  description = "Whether web_url's host has its DNS outside production's Route 53 zone (such as www.<base_domain>). A person then adds the records in output web.dns (decision 0083)."
  type        = bool
  default     = false
}

variable "web_redirect_hosts" {
  description = "Hosts in production's zone that send visitors to web_url, such as the bare <base_domain>."
  type        = list(string)
  default     = []
}

variable "web_oidc_client_id" {
  description = "The client ID of the web application in production's Zitadel (PKCE): the web app's OIDC_CLIENT_ID. Not secret."
  type        = string
  default     = null
}

variable "oidc_audience" {
  description = "Audience required in access tokens: the ID of the project in production's Zitadel, known after its first start."
  type        = string
}

variable "meta" {
  description = "Meta's Graph API (see modules/environment): the app's id and optionally the Graph API version and instagram = false while Meta has approved Facebook only, or null to leave the inbox and posts off."
  type = object({
    app_id        = string
    graph_version = optional(string)
    instagram     = optional(bool, true)
  })
  default = null
}

variable "own_mailboxes_enabled" {
  description = "Let team members send invitations from their own mailboxes (see modules/environment). A person sets MAILBOX_SECRET_KEY's value first."
  type        = bool
  default     = false
}

variable "assist_enabled" {
  description = "Turn on the AI assistants (see modules/environment). A person sets Bedrock's data retention to none first."
  type        = bool
  default     = false
}

variable "webhooks_enabled" {
  description = "Let workspaces add outgoing webhooks (see modules/environment). A person sets WEBHOOK_SECRET_KEY's value first."
  type        = bool
  default     = false
}

variable "map_tiles_enabled" {
  description = "Create the bucket for the map's basemap and let the API read it (see modules/environment)."
  type        = bool
  default     = false
}

variable "own_sign_in_enabled" {
  description = "Turn on Writ's own sign-in pages (decision 0069; see modules/environment). A person sets the SIGNIN_* secrets' values first."
  type        = bool
  default     = false
}

variable "error_reports_enabled" {
  description = "Let the web app's server report its errors to Writ's own error tracking (decision 0080; see modules/environment). A person sets ERROR_REPORT_KEY's value first."
  type        = bool
  default     = false
}

variable "signin_passkey_domain" {
  description = "The domain passkeys are made for; null uses web_url's host. Choose it once."
  type        = string
  default     = null
}

variable "zitadel_mail_from" {
  description = "Sender of Zitadel's own email, on a domain verified in SES, such as no-reply@mail.example.ca. Null means no-reply@<base_domain>, which SES refuses unless the bare domain is verified."
  type        = string
  default     = null
}

variable "high_availability" {
  description = "Pilot size (false): one task of each service, one NAT gateway, single-zone databases. True: two tasks of the API, web and Zitadel, a NAT gateway per zone and multi-zone databases (decision 0085)."
  type        = bool
  default     = false
}

variable "alarm_emails" {
  description = "Addresses that receive production's alarms. Empty sends them to budget_alert_emails."
  type        = list(string)
  default     = []
}
