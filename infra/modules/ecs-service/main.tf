# One Fargate workload: a task definition, its log group and task role,
# and, unless it is a one-off task such as a migration, a service that
# keeps it running.
#
# The container image is managed by the deploy workflow, not Terraform:
# each deploy registers a new revision of this task definition with the
# new image. Terraform therefore ignores which revision the service runs.
# A change made here (CPU, environment, secrets) takes effect at the next
# deploy, which starts from the latest revision.

terraform {
  required_version = ">= 1.11"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

data "aws_region" "current" {}

data "aws_iam_policy_document" "assume_ecs_tasks" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

# What the running code may do in AWS. Empty to begin with: permissions
# are added by the caller when a service needs them (S3, SES and so on).
resource "aws_iam_role" "task" {
  name               = "${var.name}-task"
  assume_role_policy = data.aws_iam_policy_document.assume_ecs_tasks.json
}

resource "aws_cloudwatch_log_group" "this" {
  name              = "/${replace(var.name, "-", "/")}"
  retention_in_days = var.log_retention_days
}

locals {
  container = merge(
    {
      name      = var.container_name
      image     = var.image
      essential = true

      readonlyRootFilesystem = var.readonly_root_filesystem

      environment = [
        for k in sort(keys(var.environment)) : { name = k, value = var.environment[k] }
      ]
      # valueFrom is a Secrets Manager ARN. ECS injects the value at start;
      # it is never stored in the task definition.
      secrets = [
        for k in sort(keys(var.secrets)) : { name = k, valueFrom = var.secrets[k] }
      ]
      portMappings = var.container_port == null ? [] : [
        { containerPort = var.container_port, hostPort = var.container_port, protocol = "tcp" }
      ]

      logConfiguration = {
        logDriver = "awslogs"
        options = {
          awslogs-group         = aws_cloudwatch_log_group.this.name
          awslogs-region        = data.aws_region.current.region
          awslogs-stream-prefix = var.container_name
        }
      }

      # Set explicitly so the definition matches what ECS reports back.
      cpu            = 0
      mountPoints    = []
      volumesFrom    = []
      systemControls = []
    },
    var.entry_point == null ? {} : { entryPoint = var.entry_point },
    var.command == null ? {} : { command = var.command },
    # Seconds between SIGTERM and SIGKILL when a task stops (ECS's default
    # is 30).
    var.stop_timeout == null ? {} : { stopTimeout = var.stop_timeout },
  )
}

resource "aws_ecs_task_definition" "this" {
  family                   = var.name
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.cpu
  memory                   = var.memory
  execution_role_arn       = var.execution_role_arn
  task_role_arn            = aws_iam_role.task.arn

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = var.cpu_architecture
  }

  container_definitions = jsonencode([local.container])
}

resource "aws_ecs_service" "this" {
  count = var.create_service ? 1 : 0

  name            = var.name
  cluster         = var.cluster_arn
  task_definition = aws_ecs_task_definition.this.arn
  desired_count   = var.desired_count

  # Plain Fargate, or the capacity providers given (Fargate Spot for the
  # worker in staging). The two cannot be combined.
  launch_type = length(var.capacity_provider_strategy) == 0 ? "FARGATE" : null

  dynamic "capacity_provider_strategy" {
    for_each = var.capacity_provider_strategy
    content {
      capacity_provider = capacity_provider_strategy.value.capacity_provider
      weight            = capacity_provider_strategy.value.weight
      base              = capacity_provider_strategy.value.base
    }
  }

  # Moving a service to a capacity provider strategy needs a new
  # deployment (the provider requires it to update the strategy).
  force_new_deployment = length(var.capacity_provider_strategy) > 0

  network_configuration {
    subnets          = var.subnet_ids
    security_groups  = var.security_group_ids
    assign_public_ip = false
  }

  dynamic "load_balancer" {
    for_each = var.target_group_arn == null ? [] : [var.target_group_arn]
    content {
      target_group_arn = load_balancer.value
      container_name   = var.container_name
      container_port   = var.container_port
    }
  }

  health_check_grace_period_seconds = var.target_group_arn == null ? null : 30

  # Keep the old tasks until the new ones are healthy. If they never
  # become healthy, ECS returns to the previous revision by itself.
  deployment_minimum_healthy_percent = 100
  deployment_maximum_percent         = 200
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  enable_ecs_managed_tags = true
  propagate_tags          = "SERVICE"

  lifecycle {
    ignore_changes = [task_definition]
  }
}

# Working hours (var.schedule): Application Auto Scaling sets the service
# to desired_count tasks at schedule.start and to none at schedule.stop,
# on schedule.timezone's clock (daylight saving time included). The
# scheduled actions own the task count afterwards, so the target's own
# minimum and maximum are only its starting values.
locals {
  scheduled   = var.create_service && var.schedule != null
  resource_id = "service/${element(split("/", var.cluster_arn), length(split("/", var.cluster_arn)) - 1)}/${var.name}"
}

resource "aws_appautoscaling_target" "this" {
  count = local.scheduled ? 1 : 0

  service_namespace  = "ecs"
  scalable_dimension = "ecs:service:DesiredCount"
  resource_id        = local.resource_id
  min_capacity       = var.desired_count
  max_capacity       = var.desired_count

  lifecycle {
    # The scheduled actions change these every morning and evening.
    ignore_changes = [min_capacity, max_capacity]
  }

  depends_on = [aws_ecs_service.this]
}

resource "aws_appautoscaling_scheduled_action" "start" {
  count = local.scheduled ? 1 : 0

  name               = "${var.name}-start"
  service_namespace  = aws_appautoscaling_target.this[0].service_namespace
  scalable_dimension = aws_appautoscaling_target.this[0].scalable_dimension
  resource_id        = aws_appautoscaling_target.this[0].resource_id
  schedule           = var.schedule.start
  timezone           = var.schedule.timezone

  scalable_target_action {
    min_capacity = var.desired_count
    max_capacity = var.desired_count
  }
}

resource "aws_appautoscaling_scheduled_action" "stop" {
  count = local.scheduled ? 1 : 0

  name               = "${var.name}-stop"
  service_namespace  = aws_appautoscaling_target.this[0].service_namespace
  scalable_dimension = aws_appautoscaling_target.this[0].scalable_dimension
  resource_id        = aws_appautoscaling_target.this[0].resource_id
  schedule           = var.schedule.stop
  timezone           = var.schedule.timezone

  scalable_target_action {
    min_capacity = 0
    max_capacity = 0
  }

  # Actions on one target run in order; keep start first.
  depends_on = [aws_appautoscaling_scheduled_action.start]
}
