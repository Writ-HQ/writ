# Plans against a mocked AWS provider: no credentials, nothing created.
# Run with `terraform init -backend=false && terraform test`.

mock_provider "aws" {
  # The provider checks that policies are JSON even when mocked.
  mock_data "aws_iam_policy_document" {
    defaults = {
      json = "{\"Version\":\"2012-10-17\",\"Statement\":[]}"
    }
  }
  mock_data "aws_availability_zones" {
    defaults = {
      names = ["ca-central-1a", "ca-central-1b", "ca-central-1d"]
    }
  }
  mock_data "aws_caller_identity" {
    defaults = {
      account_id = "123456789012"
    }
  }
  mock_data "aws_region" {
    defaults = {
      region = "ca-central-1"
    }
  }
}

variables {
  name               = "writ-test-api"
  container_name     = "api"
  cluster_arn        = "arn:aws:ecs:ca-central-1:123456789012:cluster/writ-test"
  image              = "123456789012.dkr.ecr.ca-central-1.amazonaws.com/writ-test-api:bootstrap"
  execution_role_arn = "arn:aws:iam::123456789012:role/writ-test-app-execution"
  container_port     = 8080
  subnet_ids         = ["subnet-0aaaaaaaaaaaaaaaa"]
  security_group_ids = ["sg-0123456789abcdef0"]
  secrets            = { DATABASE_URL = "arn:aws:secretsmanager:ca-central-1:123456789012:secret:example" }
  environment        = { PORT = "8080" }
}

run "service" {
  command = plan

  assert {
    condition     = aws_ecs_service.this[0].network_configuration[0].assign_public_ip == false
    error_message = "Tasks must not have public addresses."
  }
  assert {
    condition     = aws_ecs_service.this[0].deployment_circuit_breaker[0].rollback == true
    error_message = "A failed deployment must roll back by itself."
  }
  assert {
    condition     = jsondecode(aws_ecs_task_definition.this.container_definitions)[0].secrets[0].name == "DATABASE_URL"
    error_message = "Secrets must be injected by reference."
  }
  assert {
    condition     = !strcontains(jsonencode(jsondecode(aws_ecs_task_definition.this.container_definitions)[0].environment), "DATABASE_URL")
    error_message = "Credentials must not appear as plain environment variables."
  }
  assert {
    condition     = aws_cloudwatch_log_group.this.name == "/writ/test/api" && aws_cloudwatch_log_group.this.retention_in_days == 30
    error_message = "Logs go to a named group with a retention period."
  }
  # The defaults keep production as it was: x86, plain Fargate, always on.
  assert {
    condition     = aws_ecs_task_definition.this.runtime_platform[0].cpu_architecture == "X86_64"
    error_message = "Tasks are x86 by default."
  }
  assert {
    condition     = aws_ecs_service.this[0].launch_type == "FARGATE" && length(aws_ecs_service.this[0].capacity_provider_strategy) == 0
    error_message = "Services run on plain Fargate by default."
  }
  assert {
    condition     = length(aws_appautoscaling_target.this) == 0 && length(aws_appautoscaling_scheduled_action.start) == 0 && length(aws_appautoscaling_scheduled_action.stop) == 0
    error_message = "No working-hours schedule by default."
  }
  assert {
    condition     = !contains(keys(jsondecode(aws_ecs_task_definition.this.container_definitions)[0]), "stopTimeout")
    error_message = "Without stop_timeout, ECS's default applies."
  }
}

run "graviton_spot_and_working_hours" {
  command = plan

  variables {
    cpu_architecture           = "ARM64"
    stop_timeout               = 90
    capacity_provider_strategy = [{ capacity_provider = "FARGATE_SPOT", weight = 1 }]
    schedule = {
      timezone = "America/Toronto"
      start    = "cron(0 8 ? * MON-FRI *)"
      stop     = "cron(0 20 ? * MON-FRI *)"
    }
  }

  assert {
    condition     = aws_ecs_task_definition.this.runtime_platform[0].cpu_architecture == "ARM64"
    error_message = "The task definition asks for Graviton."
  }
  assert {
    condition     = jsondecode(aws_ecs_task_definition.this.container_definitions)[0].stopTimeout == 90
    error_message = "stop_timeout reaches the container definition."
  }
  assert {
    condition = (one(aws_ecs_service.this[0].capacity_provider_strategy).capacity_provider == "FARGATE_SPOT" &&
    aws_ecs_service.this[0].force_new_deployment == true)
    error_message = "With a strategy, the service runs on Fargate Spot instead of the launch type."
  }
  assert {
    condition = (aws_appautoscaling_target.this[0].resource_id == "service/writ-test/writ-test-api" &&
      aws_appautoscaling_target.this[0].scalable_dimension == "ecs:service:DesiredCount" &&
    aws_appautoscaling_target.this[0].min_capacity == 1 && aws_appautoscaling_target.this[0].max_capacity == 1)
    error_message = "The service is a scalable target named by cluster and service."
  }
  assert {
    condition = (aws_appautoscaling_scheduled_action.start[0].schedule == "cron(0 8 ? * MON-FRI *)" &&
      aws_appautoscaling_scheduled_action.start[0].timezone == "America/Toronto" &&
      aws_appautoscaling_scheduled_action.start[0].scalable_target_action[0].min_capacity == "1" &&
    aws_appautoscaling_scheduled_action.start[0].scalable_target_action[0].max_capacity == "1")
    error_message = "At the start of working hours, the service gets its tasks back, on Toronto's clock."
  }
  assert {
    condition = (aws_appautoscaling_scheduled_action.stop[0].schedule == "cron(0 20 ? * MON-FRI *)" &&
      aws_appautoscaling_scheduled_action.stop[0].timezone == "America/Toronto" &&
      aws_appautoscaling_scheduled_action.stop[0].scalable_target_action[0].min_capacity == "0" &&
    aws_appautoscaling_scheduled_action.stop[0].scalable_target_action[0].max_capacity == "0")
    error_message = "At the end of working hours, the service goes to no tasks."
  }
}

run "stop_timeout_is_bounded" {
  command = plan

  variables {
    stop_timeout = 300
  }

  expect_failures = [var.stop_timeout]
}

run "architecture_must_be_known" {
  command = plan

  variables {
    cpu_architecture = "arm64"
  }

  expect_failures = [var.cpu_architecture]
}

run "one_off_task" {
  command = plan

  variables {
    create_service = false
    container_port = null
    entry_point    = ["/migrate"]
    command        = ["up"]
  }

  assert {
    condition     = length(aws_ecs_service.this) == 0
    error_message = "A one-off task has no service."
  }
  assert {
    condition     = jsondecode(aws_ecs_task_definition.this.container_definitions)[0].entryPoint == ["/migrate"]
    error_message = "The entrypoint override must reach the container definition."
  }
}

# A task of two containers behind two target groups, as Zitadel runs
# (decision 0033): the API and its login UI, which waits for the API to be
# healthy.
run "sidecar_and_two_target_groups" {
  command = plan

  variables {
    target_group_arn = "arn:aws:elasticloadbalancing:ca-central-1:123456789012:targetgroup/writ-test-api/0123456789abcdef"
    health_check     = { command = ["CMD", "/app/zitadel", "ready"] }
    sidecars = [{
      name                     = "login"
      image                    = "123456789012.dkr.ecr.ca-central-1.amazonaws.com/writ-test-login:v1"
      port                     = 3000
      readonly_root_filesystem = false
      secrets                  = { TOKEN = "arn:aws:secretsmanager:ca-central-1:123456789012:secret:token" }
      depends_on               = [{ container_name = "api", condition = "HEALTHY" }]
    }]
    additional_target_groups = [{
      target_group_arn = "arn:aws:elasticloadbalancing:ca-central-1:123456789012:targetgroup/writ-test-login/0123456789abcdef"
      container_name   = "login"
      container_port   = 3000
    }]
    health_check_grace_period_seconds = 120
  }

  assert {
    condition     = [for c in jsondecode(aws_ecs_task_definition.this.container_definitions) : c.name] == ["api", "login"]
    error_message = "The main container comes first, then the sidecar."
  }
  assert {
    condition = (jsondecode(aws_ecs_task_definition.this.container_definitions)[1].dependsOn == [{ containerName = "api", condition = "HEALTHY" }] &&
    jsondecode(aws_ecs_task_definition.this.container_definitions)[0].healthCheck.command == ["CMD", "/app/zitadel", "ready"])
    error_message = "The sidecar starts once the main container's health check passes."
  }
  assert {
    condition     = jsondecode(aws_ecs_task_definition.this.container_definitions)[1].secrets == [{ name = "TOKEN", valueFrom = "arn:aws:secretsmanager:ca-central-1:123456789012:secret:token" }]
    error_message = "A sidecar's secrets are injected by reference too."
  }
  assert {
    condition     = jsondecode(aws_ecs_task_definition.this.container_definitions)[1].logConfiguration.options["awslogs-stream-prefix"] == "login"
    error_message = "A sidecar logs to the same group under its own prefix."
  }
  assert {
    condition = ([for lb in aws_ecs_service.this[0].load_balancer : "${lb.container_name}:${lb.container_port}"] == ["api:8080", "login:3000"] &&
    aws_ecs_service.this[0].health_check_grace_period_seconds == 120)
    error_message = "The service registers each container with its own target group."
  }
}

# A one-off task whose second container copies what the first wrote to a
# shared volume, once the first has succeeded.
run "one_off_task_with_a_shared_volume" {
  command = plan

  variables {
    create_service = false
    container_port = null
    essential      = false
    user           = "0"
    volumes        = ["bootstrap"]
    mount_points   = [{ source_volume = "bootstrap", container_path = "/zitadel/bootstrap" }]
    sidecars = [{
      name         = "copy"
      image        = "public.ecr.aws/aws-cli/aws-cli:2"
      mount_points = [{ source_volume = "bootstrap", container_path = "/zitadel/bootstrap", read_only = true }]
      depends_on   = [{ container_name = "api", condition = "SUCCESS" }]
    }]
  }

  assert {
    condition     = one(aws_ecs_task_definition.this.volume).name == "bootstrap"
    error_message = "The task has the shared volume."
  }
  assert {
    condition = (jsondecode(aws_ecs_task_definition.this.container_definitions)[0].essential == false &&
      jsondecode(aws_ecs_task_definition.this.container_definitions)[0].user == "0" &&
      jsondecode(aws_ecs_task_definition.this.container_definitions)[1].essential == true &&
    jsondecode(aws_ecs_task_definition.this.container_definitions)[1].mountPoints == [{ sourceVolume = "bootstrap", containerPath = "/zitadel/bootstrap", readOnly = true }])
    error_message = "The copier decides how the task ends and only reads the volume."
  }
}

run "sidecar_condition_must_be_known" {
  command = plan

  variables {
    sidecars = [{
      name       = "login"
      image      = "example"
      depends_on = [{ container_name = "api", condition = "READY" }]
    }]
  }

  expect_failures = [var.sidecars]
}
