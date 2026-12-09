# Working hours (var.office_hours, issue #81): staging runs on weekdays
# from start_hour to stop_hour on the office's clock and is off otherwise.
# With the defaults (08:00 to 20:00, America/Toronto), on each weekday:
#
#   07:30  the database starts (EventBridge Scheduler, RDS StartDBInstance)
#   07:45  Zitadel gets its tasks back (with zitadel_enabled; its own
#          database starts with Writ's at 07:30 and stops with it)
#   08:00  the API, web and worker services get their tasks back
#          (Application Auto Scaling scheduled actions, in ecs-service)
#   08:20  alarms are unmuted; one still in ALARM is sent then
#   08:30  the daily retention purge runs (purge.tf)
#   19:55  alarms about the services and the database are muted
#   20:00  the services, Zitadel included, go to no tasks
#   20:15  the databases stop (RDS StopDBInstance)
#
# From Friday evening to Monday morning everything stays off. Each
# schedule names its time zone, so daylight saving time is followed.
#
# RDS starts a stopped instance by itself after seven days; the weekday
# stop action stops it again that evening, so it never runs long unnoticed.
#
# Redis, the load balancer, the WAF and the NAT stay on: they cost the
# same either way or cannot be stopped, and Redis keeps rate limiting
# testable.
#
# Applies must happen in working hours: a stopped database cannot be
# modified, and an apply at night would set the services' task counts back
# (docs/runbooks/staging.md).

locals {
  hours_on = var.office_hours != null

  # Cron expressions (minute hour day-of-month month day-of-week year) on
  # var.office_hours.timezone's clock.
  hours = local.hours_on ? {
    db_start       = "cron(30 ${var.office_hours.start_hour - 1} ? * MON-FRI *)"
    zitadel_start  = "cron(45 ${var.office_hours.start_hour - 1} ? * MON-FRI *)"
    services_start = "cron(0 ${var.office_hours.start_hour} ? * MON-FRI *)"
    purge          = "cron(30 ${var.office_hours.start_hour} ? * MON-FRI *)"
    services_stop  = "cron(0 ${var.office_hours.stop_hour} ? * MON-FRI *)"
    db_stop        = "cron(15 ${var.office_hours.stop_hour} ? * MON-FRI *)"
  } : null

  service_schedule = local.hours_on ? {
    timezone = var.office_hours.timezone
    start    = local.hours.services_start
    stop     = local.hours.services_stop
  } : null

  # Zitadel (decision 0033) starts a quarter of an hour before the API, so
  # that sign-in works when the API does, and stops with the services.
  zitadel_schedule = local.hours_on ? {
    timezone = var.office_hours.timezone
    start    = local.hours.zitadel_start
    stop     = local.hours.services_stop
  } : null

  purge_schedule = local.hours_on ? local.hours.purge : var.purge_schedule
  purge_timezone = local.hours_on ? var.office_hours.timezone : var.purge_timezone

  # Alarms are muted from five minutes before stop_hour until twenty
  # minutes past start_hour: a weeknight, or Friday evening to Monday
  # morning. Minutes from mute to unmute:
  mute_night_minutes = local.hours_on ? (
    (24 * 60 - ((var.office_hours.stop_hour - 1) * 60 + 55)) + (var.office_hours.start_hour * 60 + 20)
  ) : 0
  mute_windows = local.hours_on ? {
    weeknights = { days = "MON-THU", minutes = local.mute_night_minutes }
    weekend    = { days = "FRI", minutes = local.mute_night_minutes + 2 * 24 * 60 }
  } : {}
}

# --- The database ------------------------------------------------------------

# Its own group, so that a failed stop or start (for example, stopping an
# instance someone already stopped) does not raise the purge's
# "not started" alarm, which watches the purge's group.
resource "aws_scheduler_schedule_group" "office_hours" {
  count = local.hours_on ? 1 : 0

  name = "${local.name}-office-hours"
}

data "aws_iam_policy_document" "office_hours" {
  count = local.hours_on ? 1 : 0

  statement {
    sid       = "StartAndStopTheDatabase"
    actions   = ["rds:StartDBInstance", "rds:StopDBInstance"]
    resources = concat([module.database.arn], module.zitadel_database[*].arn)
  }
}

resource "aws_iam_role" "office_hours" {
  count = local.hours_on ? 1 : 0

  name               = "${local.name}-office-hours"
  assume_role_policy = data.aws_iam_policy_document.assume_scheduler.json
}

resource "aws_iam_role_policy" "office_hours" {
  count = local.hours_on ? 1 : 0

  name   = "start-stop-database"
  role   = aws_iam_role.office_hours[0].id
  policy = data.aws_iam_policy_document.office_hours[0].json
}

# EventBridge Scheduler's universal targets call the RDS API directly:
# arn:aws:scheduler:::aws-sdk:rds:<action>, with the action's parameters
# as input.
resource "aws_scheduler_schedule" "database" {
  for_each = local.hours_on ? {
    start = { action = "startDBInstance", expression = local.hours.db_start, what = "Starts the database before working hours." }
    stop  = { action = "stopDBInstance", expression = local.hours.db_stop, what = "Stops the database after working hours." }
  } : {}

  name        = "${local.name}-database-${each.key}"
  group_name  = aws_scheduler_schedule_group.office_hours[0].name
  description = "${each.value.what} (issue #81)"

  schedule_expression          = each.value.expression
  schedule_expression_timezone = var.office_hours.timezone

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = "arn:aws:scheduler:::aws-sdk:rds:${each.value.action}"
    role_arn = aws_iam_role.office_hours[0].arn
    input    = jsonencode({ DbInstanceIdentifier = module.database.identifier })

    retry_policy {
      maximum_event_age_in_seconds = 1800
      maximum_retry_attempts       = 3
    }
  }

  lifecycle {
    # A stopped instance is neither backed up nor maintained: both windows
    # must move into working hours (UTC, in variables_costs.tf).
    precondition {
      condition     = var.db_backup_window != "07:00-08:00" && var.db_maintenance_window != "sun:08:30-sun:09:30"
      error_message = "With office_hours, set db_backup_window and db_maintenance_window to times inside working hours (UTC)."
    }
  }
}

# Zitadel's own database (decision 0033) keeps the same hours as Writ's.
resource "aws_scheduler_schedule" "zitadel_database" {
  for_each = local.hours_on && local.zitadel_on ? {
    start = { action = "startDBInstance", expression = local.hours.db_start, what = "Starts Zitadel's database before working hours." }
    stop  = { action = "stopDBInstance", expression = local.hours.db_stop, what = "Stops Zitadel's database after working hours." }
  } : {}

  name        = "${local.name}-zitadel-database-${each.key}"
  group_name  = aws_scheduler_schedule_group.office_hours[0].name
  description = "${each.value.what} (issue #81, decision 0033)"

  schedule_expression          = each.value.expression
  schedule_expression_timezone = var.office_hours.timezone

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = "arn:aws:scheduler:::aws-sdk:rds:${each.value.action}"
    role_arn = aws_iam_role.office_hours[0].arn
    input    = jsonencode({ DbInstanceIdentifier = module.zitadel_database[0].identifier })

    retry_policy {
      maximum_event_age_in_seconds = 1800
      maximum_retry_attempts       = 3
    }
  }
}

# --- Alarms ------------------------------------------------------------------

# The alarms about what is switched off at night: the load balancer's
# targets, the worker and the database. CloudWatch keeps evaluating them;
# only their emails are held back. When a window ends, an alarm whose
# state differs from its state when the window began sends its message
# then, so a morning start that failed is still reported at 08:20.
# Redis and the purge's alarms are not muted.
resource "aws_cloudwatch_alarm_mute_rule" "office_hours" {
  for_each = local.mute_windows

  name        = "${local.name}-off-hours-${each.key}"
  description = "Mute ${var.environment}'s service and database alarms while it is off outside working hours (issue #81)."

  rule {
    schedule {
      expression = "cron(55 ${var.office_hours.stop_hour - 1} * * ${each.value.days})"
      duration = (each.value.minutes >= 24 * 60
        ? format("P%dDT%dH%dM", floor(each.value.minutes / (24 * 60)), floor((each.value.minutes % (24 * 60)) / 60), each.value.minutes % 60)
        : format("PT%dH%dM", floor(each.value.minutes / 60), each.value.minutes % 60)
      )
      timezone = var.office_hours.timezone
    }
  }

  mute_targets {
    alarm_names = sort(concat(
      [for a in aws_cloudwatch_metric_alarm.alb_5xx_rate : a.alarm_name],
      [for a in aws_cloudwatch_metric_alarm.unhealthy_targets : a.alarm_name],
      [for a in aws_cloudwatch_metric_alarm.no_healthy_targets : a.alarm_name],
      aws_cloudwatch_metric_alarm.worker_not_running[*].alarm_name,
      aws_cloudwatch_metric_alarm.worker_errors[*].alarm_name,
      [
        aws_cloudwatch_metric_alarm.db_cpu.alarm_name,
        aws_cloudwatch_metric_alarm.db_free_storage.alarm_name,
        aws_cloudwatch_metric_alarm.db_freeable_memory.alarm_name,
      ],
      # Zitadel's, which goes off with the rest (zitadel_alarms.tf).
      [for a in aws_cloudwatch_metric_alarm.zitadel : a.alarm_name],
      aws_cloudwatch_metric_alarm.zitadel_5xx_rate[*].alarm_name,
    ))
  }
}
