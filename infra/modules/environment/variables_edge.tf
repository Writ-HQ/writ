# Variables for the load balancer's access logs (alb_logs.tf), the web
# application firewall (waf.tf) and the service alarms
# (service_alarms.tf). Issue #80.

# --- Load balancer access logs ----------------------------------------------

variable "alb_access_logs_retention_days" {
  description = "Days the load balancer's access logs are kept. They hold client IP addresses: personal data."
  type        = number
  default     = 90

  validation {
    condition     = var.alb_access_logs_retention_days >= 7 && var.alb_access_logs_retention_days <= 365
    error_message = "alb_access_logs_retention_days must be 7 to 365."
  }
}

# --- Web application firewall -------------------------------------------------

variable "waf_enabled" {
  description = "Put an AWS WAF web ACL in front of the load balancer."
  type        = bool
  default     = true
}

variable "waf_mode" {
  description = "block: the firewall's rules block what they match. count: they only count and log it, to watch real traffic first."
  type        = string
  default     = "block"

  validation {
    condition     = contains(["block", "count"], var.waf_mode)
    error_message = "waf_mode must be block or count."
  }
}

variable "waf_rate_limit" {
  description = "Requests one client address may make in five minutes before the firewall stops it. An office's staff share one address."
  type        = number
  default     = 3000

  validation {
    condition     = var.waf_rate_limit >= 100 && var.waf_rate_limit <= 2000000000
    error_message = "waf_rate_limit must be at least 100."
  }
}

variable "waf_log_retention_days" {
  description = "Days the firewall's log (blocked and counted requests) is kept. It holds client IP addresses."
  type        = number
  default     = 90

  validation {
    condition     = contains([1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180, 365], var.waf_log_retention_days)
    error_message = "waf_log_retention_days must be a CloudWatch Logs retention period of a year or less (1, 3, 5, 7, 14, 30, 60, 90, 120, 150, 180 or 365)."
  }
}

# --- Service alarms -----------------------------------------------------------

variable "alarm_5xx_rate_percent" {
  description = "Share of requests, in percent over five minutes, answered with a 5xx by the targets (or by the load balancer itself) that raises the alarm."
  type        = number
  default     = 5
}

variable "alarm_5xx_min_requests" {
  description = "Requests in five minutes below which the 5xx rate is not judged, so that one error on a quiet night does not page anyone."
  type        = number
  default     = 20
}

variable "alarm_db_cpu_percent" {
  description = "Database CPU, in percent averaged over 15 minutes, that raises the alarm."
  type        = number
  default     = 80
}

variable "alarm_db_free_storage_gb" {
  description = "Free database storage, in GB, below which the alarm is raised."
  type        = number
  default     = 2
}

variable "alarm_db_freeable_memory_mb" {
  description = "Freeable database memory, in MB, below which the alarm is raised."
  type        = number
  default     = 100
}

variable "alarm_redis_memory_percent" {
  description = "Redis memory in use, in percent of what it may use, that raises the alarm."
  type        = number
  default     = 80
}
