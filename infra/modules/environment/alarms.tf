# Where alarms go: one SNS topic per environment, emailed to
# alarm_emails (the budget alert addresses when empty). Each address must
# confirm the subscription from the email AWS sends.
#
# Alarm messages carry names and counts, never personal data, so the
# topic uses SNS's default encryption at rest; EventBridge cannot publish
# to a topic encrypted with the AWS-managed key.

locals {
  alarm_emails = length(var.alarm_emails) > 0 ? var.alarm_emails : var.budget_alert_emails
}

resource "aws_sns_topic" "alarms" {
  name = "${local.name}-alarms"
}

resource "aws_sns_topic_subscription" "alarms" {
  for_each = toset(local.alarm_emails)

  topic_arn = aws_sns_topic.alarms.arn
  protocol  = "email"
  endpoint  = each.value
}

# CloudWatch alarms and EventBridge rules in this account may publish.
data "aws_iam_policy_document" "alarms_topic" {
  statement {
    sid       = "CloudWatchAlarms"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.alarms.arn]
    principals {
      type        = "Service"
      identifiers = ["cloudwatch.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
  }

  statement {
    sid       = "EventBridgeRules"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.alarms.arn]
    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
  }
}

resource "aws_sns_topic_policy" "alarms" {
  arn    = aws_sns_topic.alarms.arn
  policy = data.aws_iam_policy_document.alarms_topic.json
}

# Jobs that failed for good, and worker errors. River logs a job's last
# failed attempt as "<name>: Job errored" and a panic as "<name>: Job
# panicked", at INFO (an attempt it will retry says "...; retrying" and is
# not counted); the worker and River log anything broken at ERROR. The
# lines name the job by kind and id only.
resource "aws_cloudwatch_log_metric_filter" "worker_errors" {
  count = var.worker_enabled ? 1 : 0

  name           = "${local.name}-worker-errors"
  log_group_name = module.worker[0].log_group_name
  pattern        = "{ ($.level = \"ERROR\") || ($.msg = \"*: Job errored\") || ($.msg = \"*: Job panicked\") }"

  metric_transformation {
    name          = "WorkerErrors"
    namespace     = "Writ/${var.environment}"
    value         = "1"
    default_value = "0"
  }
}

resource "aws_cloudwatch_metric_alarm" "worker_errors" {
  count = var.worker_enabled ? 1 : 0

  alarm_name          = "${local.name}-worker-errors"
  alarm_description   = "Background jobs failed for good, or the worker logged errors. See the log group ${module.worker[0].log_group_name}."
  namespace           = "Writ/${var.environment}"
  metric_name         = aws_cloudwatch_log_metric_filter.worker_errors[0].metric_transformation[0].name
  statistic           = "Sum"
  period              = 900
  evaluation_periods  = 1
  threshold           = var.worker_error_alarm_threshold
  comparison_operator = "GreaterThanOrEqualToThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  ok_actions          = [aws_sns_topic.alarms.arn]
}

# The worker service should always have a task running.
resource "aws_cloudwatch_metric_alarm" "worker_not_running" {
  count = var.worker_enabled && var.worker_desired_count > 0 ? 1 : 0

  alarm_name          = "${local.name}-worker-not-running"
  alarm_description   = "No background worker task is running: imports, exports, email and posts wait."
  namespace           = "AWS/ECS"
  metric_name         = "CPUUtilization"
  dimensions          = { ClusterName = aws_ecs_cluster.this.name, ServiceName = local.workloads.worker }
  statistic           = "SampleCount"
  period              = 300
  evaluation_periods  = 3
  threshold           = 1
  comparison_operator = "LessThanThreshold"
  treat_missing_data  = "breaching"
  alarm_actions       = [aws_sns_topic.alarms.arn]
  ok_actions          = [aws_sns_topic.alarms.arn]
}
