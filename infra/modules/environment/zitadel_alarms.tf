# Alarms about Zitadel (decision 0033), to the alarms topic with their
# recoveries, like the rest. Its two target groups' unhealthy and no
# healthy target alarms are in service_alarms.tf. With office_hours they
# are muted while staging is off (office_hours.tf).
#
# Writ's API turns an unreachable Zitadel into 503s, which the
# environment's own 5xx alarms also see.

# Zitadel's ERROR lines (JSON on stderr, ZITADEL_INSTRUMENTATION_LOG_STDERR).
resource "aws_cloudwatch_log_metric_filter" "zitadel_errors" {
  count = local.zitadel_on ? 1 : 0

  name           = "${local.name}-zitadel-errors"
  log_group_name = module.zitadel[0].log_group_name
  pattern        = "{ $.level = \"ERROR\" }"

  metric_transformation {
    name          = "ZitadelErrors"
    namespace     = "Writ/${var.environment}"
    value         = "1"
    default_value = "0"
  }
}

locals {
  zitadel_alarms = local.zitadel_on ? merge(
    {
      db-cpu = {
        description = "Zitadel's database CPU above ${var.alarm_db_cpu_percent}% for 15 minutes. On a burstable instance, check CPUCreditBalance too."
        namespace   = "AWS/RDS", metric = "CPUUtilization", statistic = "Average", period = 300, periods = 3
        dimensions  = { DBInstanceIdentifier = module.zitadel_database[0].identifier }
        threshold   = var.alarm_db_cpu_percent, comparison = "GreaterThanThreshold", missing = "missing"
      }
      db-free-storage = {
        description = "Less than ${var.alarm_db_free_storage_gb} GB of Zitadel's database storage free. Its event store only grows: raise zitadel_db_allocated_storage_gb before it runs out, or sign-in stops."
        namespace   = "AWS/RDS", metric = "FreeStorageSpace", statistic = "Minimum", period = 300, periods = 2
        dimensions  = { DBInstanceIdentifier = module.zitadel_database[0].identifier }
        threshold   = var.alarm_db_free_storage_gb * 1024 * 1024 * 1024, comparison = "LessThanThreshold", missing = "missing"
      }
      db-freeable-memory = {
        description = "Less than ${var.alarm_db_freeable_memory_mb} MB of Zitadel's database memory free for 15 minutes."
        namespace   = "AWS/RDS", metric = "FreeableMemory", statistic = "Average", period = 300, periods = 3
        dimensions  = { DBInstanceIdentifier = module.zitadel_database[0].identifier }
        threshold   = var.alarm_db_freeable_memory_mb * 1024 * 1024, comparison = "LessThanThreshold", missing = "missing"
      }
      db-connections = {
        description = "More than ${var.zitadel_alarm_db_connections} connections to Zitadel's database for 10 minutes."
        namespace   = "AWS/RDS", metric = "DatabaseConnections", statistic = "Maximum", period = 300, periods = 2
        dimensions  = { DBInstanceIdentifier = module.zitadel_database[0].identifier }
        threshold   = var.zitadel_alarm_db_connections, comparison = "GreaterThanThreshold", missing = "missing"
      }
      errors = {
        description = "Zitadel logged errors. See the log group ${module.zitadel[0].log_group_name}."
        namespace   = "Writ/${var.environment}", metric = "ZitadelErrors", statistic = "Sum", period = 900, periods = 1
        dimensions  = {}
        threshold   = var.zitadel_error_alarm_threshold, comparison = "GreaterThanOrEqualToThreshold", missing = "notBreaching"
      }
    },
    # No task running while one should: nobody can sign in.
    var.zitadel_desired_count > 0 ? {
      not-running = {
        description = "No Zitadel task is running: nobody can sign in, and the API answers 503."
        namespace   = "AWS/ECS", metric = "CPUUtilization", statistic = "SampleCount", period = 300, periods = 3
        dimensions  = { ClusterName = aws_ecs_cluster.this.name, ServiceName = local.zitadel_workloads.service }
        threshold   = 1, comparison = "LessThanThreshold", missing = "breaching"
      }
    } : {},
  ) : {}
}

resource "aws_cloudwatch_metric_alarm" "zitadel" {
  for_each = local.zitadel_alarms

  alarm_name          = "${local.name}-zitadel-${each.key}"
  alarm_description   = each.value.description
  namespace           = each.value.namespace
  metric_name         = each.value.metric
  dimensions          = length(each.value.dimensions) > 0 ? each.value.dimensions : null
  statistic           = each.value.statistic
  period              = each.value.period
  evaluation_periods  = each.value.periods
  threshold           = each.value.threshold
  comparison_operator = each.value.comparison
  treat_missing_data  = each.value.missing
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions

  depends_on = [aws_cloudwatch_log_metric_filter.zitadel_errors]
}

# Share of requests to the auth host answered with a 5xx by Zitadel or its
# login UI, over five minutes, judged once there are
# alarm_5xx_min_requests of them.
resource "aws_cloudwatch_metric_alarm" "zitadel_5xx_rate" {
  count = local.zitadel_on ? 1 : 0

  alarm_name          = "${local.name}-zitadel-5xx-rate"
  alarm_description   = "More than ${var.alarm_5xx_rate_percent}% of requests to ${local.zitadel_host} in five minutes were answered with a 5xx by Zitadel or its login UI. See the log group ${module.zitadel[0].log_group_name}."
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.alarm_5xx_rate_percent
  evaluation_periods  = 3
  datapoints_to_alarm = 2
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions

  metric_query {
    id          = "rate"
    label       = "Zitadel 5xx rate (%)"
    return_data = true
    expression  = "IF((FILL(req_api, 0) + FILL(req_login, 0)) >= ${var.alarm_5xx_min_requests}, 100 * (FILL(err_api, 0) + FILL(err_login, 0)) / (FILL(req_api, 0) + FILL(req_login, 0)), 0)"
  }

  dynamic "metric_query" {
    for_each = {
      err_api   = { metric = "HTTPCode_Target_5XX_Count", tg = aws_lb_target_group.zitadel[0].arn_suffix }
      err_login = { metric = "HTTPCode_Target_5XX_Count", tg = aws_lb_target_group.zitadel_login[0].arn_suffix }
      req_api   = { metric = "RequestCount", tg = aws_lb_target_group.zitadel[0].arn_suffix }
      req_login = { metric = "RequestCount", tg = aws_lb_target_group.zitadel_login[0].arn_suffix }
    }
    content {
      id = metric_query.key
      metric {
        namespace   = "AWS/ApplicationELB"
        metric_name = metric_query.value.metric
        dimensions  = { LoadBalancer = aws_lb.this.arn_suffix, TargetGroup = metric_query.value.tg }
        period      = 300
        stat        = "Sum"
      }
    }
  }
}
