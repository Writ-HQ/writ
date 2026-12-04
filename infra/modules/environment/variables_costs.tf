# Variables that make an environment cheaper to run (issue #81). The
# defaults keep an environment as it was, which is what production uses;
# staging opts in to each (docs/decisions/0003, Update).

variable "nat_instance" {
  description = "Route the private subnets through one fck-nat instance (t4g.nano) instead of a NAT gateway. See modules/network/nat_instance.tf."
  type        = bool
  default     = false
}

variable "cpu_architecture" {
  description = "CPU architecture of every task: X86_64, or ARM64 for Graviton (about 20% cheaper). The deploy workflow builds the API image for the one the task definitions name; CI builds both."
  type        = string
  default     = "X86_64"

  validation {
    condition     = contains(["X86_64", "ARM64"], var.cpu_architecture)
    error_message = "cpu_architecture must be X86_64 or ARM64."
  }
}

variable "worker_spot" {
  description = "Run the worker on Fargate Spot. AWS may stop it with two minutes' warning; River retries any job it did not finish."
  type        = bool
  default     = false
}

variable "worker_stop_timeout_seconds" {
  description = <<-EOT
    Seconds between SIGTERM and SIGKILL for the worker. The worker drains
    for up to 60 seconds (decision 0019), longer than ECS's default of 30;
    90 lets it finish, and stays inside Fargate Spot's two-minute warning.
  EOT
  type        = number
  default     = 90

  validation {
    condition     = var.worker_stop_timeout_seconds >= 65 && var.worker_stop_timeout_seconds <= 120
    error_message = "worker_stop_timeout_seconds must be 65 to 120: longer than the worker's 60-second drain, within Spot's warning."
  }
}

variable "office_hours" {
  description = <<-EOT
    Run the environment only on weekdays from start_hour to stop_hour on
    timezone's clock, or null (the default) to run it all the time. When
    set (office_hours.tf):
    - the database starts half an hour before start_hour and stops a
      quarter of an hour after stop_hour (EventBridge Scheduler);
    - the API, web and worker services get their tasks at start_hour and
      none at stop_hour (Application Auto Scaling);
    - the daily purge runs at start_hour:30 on weekdays, replacing
      purge_schedule and purge_timezone;
    - the alarms about things that are switched off are muted from five
      minutes before stop_hour until twenty minutes past start_hour, and
      over the weekend (a CloudWatch alarm mute rule).
    Redis, the load balancer and the NAT stay on.
  EOT
  type = object({
    timezone   = optional(string, "America/Toronto")
    start_hour = optional(number, 8)
    stop_hour  = optional(number, 20)
  })
  default = null

  validation {
    condition = var.office_hours == null || try(
      var.office_hours.start_hour >= 1 && var.office_hours.stop_hour <= 23 &&
      var.office_hours.start_hour < var.office_hours.stop_hour &&
      floor(var.office_hours.start_hour) == var.office_hours.start_hour &&
      floor(var.office_hours.stop_hour) == var.office_hours.stop_hour,
    false)
    error_message = "office_hours needs whole hours with 1 <= start_hour < stop_hour <= 23."
  }
}

variable "db_backup_window" {
  description = "Daily RDS backup window in UTC. With office_hours, put it inside working hours: a stopped instance is not backed up."
  type        = string
  default     = "07:00-08:00"
}

variable "db_maintenance_window" {
  description = "Weekly RDS maintenance window in UTC. With office_hours, put it inside working hours, not overlapping the backup window."
  type        = string
  default     = "sun:08:30-sun:09:30"
}
