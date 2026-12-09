variable "name" {
  description = "Full name, for example writ-staging-api. Used for the service, task family, task role and log group."
  type        = string
}

variable "container_name" {
  description = "Short name of the container, for example api."
  type        = string
}

variable "cluster_arn" {
  type = string
}

variable "image" {
  description = "Image for the first revision. Later revisions come from the deploy workflow."
  type        = string
}

variable "execution_role_arn" {
  description = "Role ECS uses to pull the image, write logs and read the secrets listed in var.secrets."
  type        = string
}

variable "cpu" {
  description = "Fargate CPU units (256 = 0.25 vCPU)."
  type        = number
  default     = 256
}

variable "memory" {
  description = "Fargate memory in MiB."
  type        = number
  default     = 512
}

variable "entry_point" {
  description = "Overrides the image's entrypoint when set."
  type        = list(string)
  default     = null
}

variable "command" {
  type    = list(string)
  default = null
}

variable "environment" {
  description = "Plain environment variables. Never put credentials here; use secrets."
  type        = map(string)
  default     = {}
}

variable "secrets" {
  description = "Environment variable name to Secrets Manager ARN (optionally with a :json-key:: suffix)."
  type        = map(string)
  default     = {}
}

variable "container_port" {
  description = "Port the container listens on, or null for a workload that serves no traffic."
  type        = number
  default     = null
}

variable "readonly_root_filesystem" {
  type    = bool
  default = true
}

variable "log_retention_days" {
  type    = number
  default = 30
}

variable "create_service" {
  description = "False for a one-off task (migration, bootstrap) that is started with run-task."
  type        = bool
  default     = true
}

variable "desired_count" {
  type    = number
  default = 1
}

variable "subnet_ids" {
  description = "Private subnets for the service's tasks."
  type        = list(string)
  default     = []
}

variable "security_group_ids" {
  type    = list(string)
  default = []
}

variable "target_group_arn" {
  description = "Load balancer target group to register with, or null."
  type        = string
  default     = null
}

variable "cpu_architecture" {
  description = "X86_64, or ARM64 for Graviton. The deploy workflow builds the image for the architecture the task definition names."
  type        = string
  default     = "X86_64"

  validation {
    condition     = contains(["X86_64", "ARM64"], var.cpu_architecture)
    error_message = "cpu_architecture must be X86_64 or ARM64."
  }
}

variable "stop_timeout" {
  description = "Seconds ECS waits after SIGTERM before it kills the container; null leaves ECS's default (30). At most 120: Fargate's limit, and Fargate Spot's warning."
  type        = number
  default     = null

  validation {
    condition     = var.stop_timeout == null || try(var.stop_timeout >= 2 && var.stop_timeout <= 120, false)
    error_message = "stop_timeout must be between 2 and 120 seconds."
  }
}

variable "capacity_provider_strategy" {
  description = "Capacity providers for the service, such as [{ capacity_provider = \"FARGATE_SPOT\", weight = 1 }]. Empty runs it on plain Fargate (launch type). The cluster must have the providers named."
  type = list(object({
    capacity_provider = string
    weight            = number
    base              = optional(number, 0)
  }))
  default = []

  validation {
    condition     = alltrue([for s in var.capacity_provider_strategy : contains(["FARGATE", "FARGATE_SPOT"], s.capacity_provider)])
    error_message = "Only the FARGATE and FARGATE_SPOT capacity providers are used."
  }
}

variable "schedule" {
  description = <<-EOT
    Working hours, or null to run all the time. start and stop are
    Application Auto Scaling cron expressions, such as
    cron(0 8 ? * MON-FRI *), on timezone's clock (an IANA name such as
    America/Toronto). At start the service gets desired_count tasks; at
    stop, none.
  EOT
  type = object({
    timezone = string
    start    = string
    stop     = string
  })
  default = null
}

variable "essential" {
  description = "Whether the task stops when the main container stops. False only for a one-off task whose sidecar decides how it ends."
  type        = bool
  default     = true
}

variable "user" {
  description = "User the main container runs as (uid or name), or null for the image's own."
  type        = string
  default     = null
}

variable "health_check" {
  description = "Health check of the main container: a command run inside it, or null. ECS replaces a service's task whose essential container stays unhealthy."
  type = object({
    command      = list(string)
    interval     = optional(number, 15)
    timeout      = optional(number, 5)
    retries      = optional(number, 3)
    start_period = optional(number, 60)
  })
  default = null
}

variable "volumes" {
  description = "Names of task-local volumes, on the task's ephemeral storage, that containers mount (mount_points). Gone when the task stops."
  type        = list(string)
  default     = []
}

variable "mount_points" {
  description = "Volumes (from var.volumes) the main container mounts."
  type = list(object({
    source_volume  = string
    container_path = string
    read_only      = optional(bool, false)
  }))
  default = []
}

variable "sidecars" {
  description = <<-EOT
    Further containers in the same task, sharing its network (localhost)
    and volumes. Their logs go to the same log group under their own
    stream prefix. depends_on starts one only once another container has
    reached a condition (START, COMPLETE, SUCCESS or HEALTHY).
  EOT
  type = list(object({
    name                     = string
    image                    = string
    essential                = optional(bool, true)
    entry_point              = optional(list(string))
    command                  = optional(list(string))
    environment              = optional(map(string), {})
    secrets                  = optional(map(string), {})
    port                     = optional(number)
    user                     = optional(string)
    readonly_root_filesystem = optional(bool, true)
    health_check = optional(object({
      command      = list(string)
      interval     = optional(number, 15)
      timeout      = optional(number, 5)
      retries      = optional(number, 3)
      start_period = optional(number, 60)
    }))
    mount_points = optional(list(object({
      source_volume  = string
      container_path = string
      read_only      = optional(bool, false)
    })), [])
    depends_on = optional(list(object({
      container_name = string
      condition      = string
    })), [])
  }))
  default = []

  validation {
    condition = alltrue(flatten([for s in var.sidecars : [
      for d in s.depends_on : contains(["START", "COMPLETE", "SUCCESS", "HEALTHY"], d.condition)
    ]]))
    error_message = "A sidecar's depends_on condition must be START, COMPLETE, SUCCESS or HEALTHY."
  }
}

variable "additional_target_groups" {
  description = "Further target groups the service registers with, each naming its container and port (a sidecar's, for example)."
  type = list(object({
    target_group_arn = string
    container_name   = string
    container_port   = number
  }))
  default = []
}

variable "health_check_grace_period_seconds" {
  description = "Seconds after a task starts during which the service ignores failed load balancer health checks."
  type        = number
  default     = 30
}
