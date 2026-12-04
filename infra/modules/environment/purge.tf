# The daily retention purge (decision 0021): `/purge retention` from the
# API image, as writ_owner, started by EventBridge Scheduler at night on
# the purge_timezone's clock (or at the start of the working day with
# office_hours, while the database runs). It is a one-off task like the migration, and
# the deploy workflow registers a new revision of it with every image;
# the schedule names the family without a revision, so it always runs
# the latest.
#
# A run that exits with anything but 0, or that the scheduler could not
# start after its retries, alerts the alarms topic.

module "purge" {
  source = "../ecs-service"

  name               = local.workloads.purge
  container_name     = "purge"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.api_image
  entry_point        = ["/purge"]
  command            = ["retention"]
  execution_role_arn = aws_iam_role.execution["purge"].arn
  log_retention_days = var.log_retention_days
  cpu_architecture   = var.cpu_architecture

  environment = merge({
    LOG_LEVEL = var.log_level
  }, local.files_environment)
  secrets = local.purge_secrets

  create_service = false
}

locals {
  # erase needs the API's erasure key; retention does not use it.
  purge_secrets = {
    DATABASE_URL = aws_secretsmanager_secret.db["owner-url"].arn
    ERASURE_KEY  = aws_secretsmanager_secret.erasure_key.arn
  }

  # The family without a revision: the latest active one.
  purge_task_family_arn = "arn:aws:ecs:${local.region}:${local.account_id}:task-definition/${module.purge.family}"
}

resource "aws_scheduler_schedule_group" "this" {
  name = local.name
}

# What the scheduler may do: start the purge task, and hand ECS the two
# roles the task runs with.
data "aws_iam_policy_document" "assume_scheduler" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["scheduler.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
  }
}

resource "aws_iam_role" "scheduler" {
  name               = "${local.name}-scheduler"
  assume_role_policy = data.aws_iam_policy_document.assume_scheduler.json
}

data "aws_iam_policy_document" "scheduler" {
  statement {
    sid       = "RunThePurge"
    actions   = ["ecs:RunTask"]
    resources = ["${local.purge_task_family_arn}:*", local.purge_task_family_arn]
    condition {
      test     = "ArnEquals"
      variable = "ecs:cluster"
      values   = [aws_ecs_cluster.this.arn]
    }
  }

  statement {
    sid       = "TagThePurge"
    actions   = ["ecs:TagResource"]
    resources = ["arn:aws:ecs:${local.region}:${local.account_id}:task/${aws_ecs_cluster.this.name}/*"]
    condition {
      test     = "StringEquals"
      variable = "ecs:CreateAction"
      values   = ["RunTask"]
    }
  }

  statement {
    sid       = "PassThePurgeRoles"
    actions   = ["iam:PassRole"]
    resources = [aws_iam_role.execution["purge"].arn, module.purge.task_role_arn]
    condition {
      test     = "StringEquals"
      variable = "iam:PassedToService"
      values   = ["ecs-tasks.amazonaws.com"]
    }
  }
}

resource "aws_iam_role_policy" "scheduler" {
  name   = "run-purge"
  role   = aws_iam_role.scheduler.id
  policy = data.aws_iam_policy_document.scheduler.json
}

resource "aws_scheduler_schedule" "purge" {
  name        = "${local.name}-purge-retention"
  group_name  = aws_scheduler_schedule_group.this.name
  description = "Daily retention purge (decision 0021)."
  state       = var.purge_schedule_enabled ? "ENABLED" : "DISABLED"

  # Inside working hours when the environment has them (office_hours.tf):
  # at night the database is stopped.
  schedule_expression          = local.purge_schedule
  schedule_expression_timezone = local.purge_timezone

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_ecs_cluster.this.arn
    role_arn = aws_iam_role.scheduler.arn

    ecs_parameters {
      task_definition_arn = local.purge_task_family_arn
      launch_type         = "FARGATE"
      task_count          = 1
      propagate_tags      = "TASK_DEFINITION"

      network_configuration {
        subnets          = module.network.private_subnet_ids
        security_groups  = [aws_security_group.tasks.id]
        assign_public_ip = false
      }
    }

    # Starting the task is retried for an hour; the purge itself is safe
    # to run twice.
    retry_policy {
      maximum_event_age_in_seconds = 3600
      maximum_retry_attempts       = 3
    }
  }
}

# The purge ran and failed: its container stopped with an exit code other
# than 0.
resource "aws_cloudwatch_event_rule" "purge_failed" {
  name        = "${local.name}-purge-failed"
  description = "The retention purge stopped with an error."
  event_pattern = jsonencode({
    source        = ["aws.ecs"]
    "detail-type" = ["ECS Task State Change"]
    detail = {
      clusterArn = [aws_ecs_cluster.this.arn]
      group      = ["family:${module.purge.family}"]
      lastStatus = ["STOPPED"]
      containers = { exitCode = [{ "anything-but" = 0 }] }
    }
  })
}

resource "aws_cloudwatch_event_target" "purge_failed" {
  rule = aws_cloudwatch_event_rule.purge_failed.name
  arn  = aws_sns_topic.alarms.arn

  input_transformer {
    input_paths = { task = "$.detail.taskArn", reason = "$.detail.stoppedReason" }
    # A JSON string; written by hand because jsonencode would escape the
    # angle brackets of the placeholders.
    input_template = "\"The retention purge in ${var.environment} failed (task <task>: <reason>). See the log group ${module.purge.log_group_name}.\""
  }
}

# The scheduler gave up starting it.
resource "aws_cloudwatch_metric_alarm" "purge_not_started" {
  alarm_name          = "${local.name}-purge-not-started"
  alarm_description   = "The scheduler could not start the retention purge. Check the scheduler role and the task definition."
  namespace           = "AWS/Scheduler"
  metric_name         = "InvocationDroppedCount"
  dimensions          = { ScheduleGroup = aws_scheduler_schedule_group.this.name }
  statistic           = "Sum"
  period              = 3600
  evaluation_periods  = 1
  threshold           = 1
  comparison_operator = "GreaterThanOrEqualToThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alarms.arn]
}
