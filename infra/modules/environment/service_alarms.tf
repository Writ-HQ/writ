# Alarms on the load balancer, the database and Redis (issue #80), to the
# alarms topic in alarms.tf. Each one also says when it is over (OK), so
# a short blip reads as two emails, not an open question. The thresholds
# are variables (variables_edge.tf); the defaults are sized for staging.
#
# Alarm messages carry metric names and numbers only, never personal
# data.

locals {
  alarm_actions = [aws_sns_topic.alarms.arn]

  # Target groups to watch, and whether each should have a task running.
  alarm_target_groups = merge(
    { api = { arn_suffix = aws_lb_target_group.api.arn_suffix, expected = var.api_desired_count > 0 } },
    { for tg in aws_lb_target_group.web : "web" => { arn_suffix = tg.arn_suffix, expected = var.web_desired_count > 0 } },
    # Zitadel's API and login UI (decision 0033).
    { for tg in aws_lb_target_group.zitadel : "zitadel" => { arn_suffix = tg.arn_suffix, expected = var.zitadel_desired_count > 0 } },
    { for tg in aws_lb_target_group.zitadel_login : "zitadel-login" => { arn_suffix = tg.arn_suffix, expected = var.zitadel_desired_count > 0 } },
  )
}

# --- Load balancer -----------------------------------------------------------

# Share of requests answered with a 5xx, over five minutes, by the
# application (target) or by the load balancer itself (no healthy target,
# a timeout, a refused connection). RequestCount leaves out requests the
# load balancer turned away before choosing a target, so for its own
# errors they are added back. Quieter than alarm_5xx_min_requests, the
# rate is taken as 0.
resource "aws_cloudwatch_metric_alarm" "alb_5xx_rate" {
  for_each = {
    target = { metric = "HTTPCode_Target_5XX_Count", who = "the application", add_errors = false }
    alb    = { metric = "HTTPCode_ELB_5XX_Count", who = "the load balancer itself", add_errors = true }
  }

  alarm_name          = "${local.name}-${each.key}-5xx-rate"
  alarm_description   = "More than ${var.alarm_5xx_rate_percent}% of requests in five minutes were answered with a 5xx by ${each.value.who}. See the load balancer's access logs and the API's log group."
  comparison_operator = "GreaterThanThreshold"
  threshold           = var.alarm_5xx_rate_percent
  evaluation_periods  = 3
  datapoints_to_alarm = 2
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions

  metric_query {
    id          = "rate"
    label       = "5xx rate (%)"
    return_data = true
    expression = (each.value.add_errors
      ? "IF((FILL(requests, 0) + FILL(errors, 0)) >= ${var.alarm_5xx_min_requests}, 100 * FILL(errors, 0) / (FILL(requests, 0) + FILL(errors, 0)), 0)"
      : "IF(FILL(requests, 0) >= ${var.alarm_5xx_min_requests}, 100 * FILL(errors, 0) / FILL(requests, 0), 0)"
    )
  }

  metric_query {
    id = "errors"
    metric {
      namespace   = "AWS/ApplicationELB"
      metric_name = each.value.metric
      dimensions  = { LoadBalancer = aws_lb.this.arn_suffix }
      period      = 300
      stat        = "Sum"
    }
  }

  metric_query {
    id = "requests"
    metric {
      namespace   = "AWS/ApplicationELB"
      metric_name = "RequestCount"
      dimensions  = { LoadBalancer = aws_lb.this.arn_suffix }
      period      = 300
      stat        = "Sum"
    }
  }
}

# A target failing its health checks (/readyz for the API: it cannot reach
# the database, or it is shutting down). Minimum over every load balancer
# node, for two of three minutes, as AWS recommends; a deploy's tasks
# draining do not count as unhealthy.
resource "aws_cloudwatch_metric_alarm" "unhealthy_targets" {
  for_each = local.alarm_target_groups

  alarm_name          = "${local.name}-${each.key}-unhealthy-targets"
  alarm_description   = "A ${each.key} task is failing its load balancer health check."
  namespace           = "AWS/ApplicationELB"
  metric_name         = "UnHealthyHostCount"
  dimensions          = { LoadBalancer = aws_lb.this.arn_suffix, TargetGroup = each.value.arn_suffix }
  statistic           = "Minimum"
  period              = 60
  evaluation_periods  = 3
  datapoints_to_alarm = 2
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

# No healthy target at all while tasks should be running: the service is
# down. The metric is missing when no target is registered, which is the
# same thing.
resource "aws_cloudwatch_metric_alarm" "no_healthy_targets" {
  for_each = { for k, v in local.alarm_target_groups : k => v if v.expected }

  alarm_name          = "${local.name}-${each.key}-no-healthy-targets"
  alarm_description   = "No ${each.key} task is healthy behind the load balancer: requests fail with 503."
  namespace           = "AWS/ApplicationELB"
  metric_name         = "HealthyHostCount"
  dimensions          = { LoadBalancer = aws_lb.this.arn_suffix, TargetGroup = each.value.arn_suffix }
  statistic           = "Maximum"
  period              = 60
  evaluation_periods  = 5
  datapoints_to_alarm = 3
  threshold           = 1
  comparison_operator = "LessThanThreshold"
  treat_missing_data  = "breaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

# --- Database ------------------------------------------------------------------

resource "aws_cloudwatch_metric_alarm" "db_cpu" {
  alarm_name          = "${local.name}-db-cpu"
  alarm_description   = "Database CPU above ${var.alarm_db_cpu_percent}% for 15 minutes. On a burstable instance, check CPUCreditBalance too."
  namespace           = "AWS/RDS"
  metric_name         = "CPUUtilization"
  dimensions          = { DBInstanceIdentifier = module.database.identifier }
  statistic           = "Average"
  period              = 300
  evaluation_periods  = 3
  threshold           = var.alarm_db_cpu_percent
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "missing"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

resource "aws_cloudwatch_metric_alarm" "db_free_storage" {
  alarm_name          = "${local.name}-db-free-storage"
  alarm_description   = "Less than ${var.alarm_db_free_storage_gb} GB of database storage free. Raise db_allocated_storage_gb before it runs out: a full database stops accepting writes."
  namespace           = "AWS/RDS"
  metric_name         = "FreeStorageSpace"
  dimensions          = { DBInstanceIdentifier = module.database.identifier }
  statistic           = "Minimum"
  period              = 300
  evaluation_periods  = 2
  threshold           = var.alarm_db_free_storage_gb * 1024 * 1024 * 1024
  comparison_operator = "LessThanThreshold"
  treat_missing_data  = "missing"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

resource "aws_cloudwatch_metric_alarm" "db_freeable_memory" {
  alarm_name          = "${local.name}-db-freeable-memory"
  alarm_description   = "Less than ${var.alarm_db_freeable_memory_mb} MB of database memory free for 15 minutes: the instance is swapping or about to."
  namespace           = "AWS/RDS"
  metric_name         = "FreeableMemory"
  dimensions          = { DBInstanceIdentifier = module.database.identifier }
  statistic           = "Average"
  period              = 300
  evaluation_periods  = 3
  threshold           = var.alarm_db_freeable_memory_mb * 1024 * 1024
  comparison_operator = "LessThanThreshold"
  treat_missing_data  = "missing"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

# --- Redis ---------------------------------------------------------------------

# Memory in use as a share of what Redis may use (maxmemory). Rate limit
# counters expire, so a rising value means more clients, or keys that do
# not expire.
resource "aws_cloudwatch_metric_alarm" "redis_memory" {
  count = local.redis_on ? 1 : 0

  alarm_name          = "${local.name}-redis-memory"
  alarm_description   = "Redis is using more than ${var.alarm_redis_memory_percent}% of its memory for 15 minutes."
  namespace           = "AWS/ElastiCache"
  metric_name         = "DatabaseMemoryUsagePercentage"
  dimensions          = { CacheClusterId = one(aws_elasticache_replication_group.redis[0].member_clusters) }
  statistic           = "Average"
  period              = 300
  evaluation_periods  = 3
  threshold           = var.alarm_redis_memory_percent
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "missing"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}
