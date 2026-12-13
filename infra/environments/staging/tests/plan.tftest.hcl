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
  domain_name         = "api.staging.example.ca"
  budget_alert_emails = ["alerts@example.ca"]
  base_domain         = "example.ca"
  oidc_audience       = "writ-api"
}

run "staging_plans" {
  command = plan

  assert {
    condition     = output.url == "https://api.staging.example.ca"
    error_message = "Staging must be served over HTTPS at the given domain."
  }
  assert {
    condition     = contains(keys(output.log_groups), "worker") && contains(keys(output.log_groups), "purge")
    error_message = "Staging runs the worker and the daily purge."
  }
  assert {
    condition     = output.waf.mode == "count" && output.waf.log_group == "aws-waf-logs-writ-staging"
    error_message = "Staging's firewall starts in count mode, logging what it would block."
  }
  assert {
    condition     = output.alb_access_logs_bucket == "writ-staging-alb-logs-123456789012"
    error_message = "Staging keeps load balancer access logs in its own bucket."
  }

  # Issue #81: the cheaper staging.
  assert {
    condition     = !output.cost.redis_enabled && jsonencode(output.cost.budget_thresholds_usd) == jsonencode([20, 40, 60])
    error_message = "Staging runs without Redis until the pilot, and warns at 20, 40 and 60 USD a month."
  }
  assert {
    condition     = output.nat.kind == "instance" && length(output.nat.public_ips) == 1
    error_message = "Staging reaches the internet through one NAT instance, not a NAT gateway."
  }
  assert {
    condition     = alltrue([for t in output.tasks : t.cpu_architecture == "ARM64"])
    error_message = "Every staging task runs on Graviton (ARM64)."
  }
  assert {
    condition     = [for k, t in output.tasks : k if t.spot] == ["worker"]
    error_message = "Only the worker runs on Fargate Spot."
  }
  assert {
    condition = (output.tasks.api.schedule.start == "cron(0 8 ? * MON-FRI *)" &&
      output.tasks.worker.schedule.stop == "cron(0 20 ? * MON-FRI *)" &&
    output.tasks.api.schedule.timezone == "America/Toronto")
    error_message = "The API and worker run weekdays 08:00 to 20:00, Toronto time."
  }
  assert {
    condition = (output.office_hours.db_start == "cron(30 7 ? * MON-FRI *)" &&
      output.office_hours.db_stop == "cron(15 20 ? * MON-FRI *)" &&
    output.office_hours.timezone == "America/Toronto")
    error_message = "The database starts at 07:30 and stops at 20:15 on weekdays."
  }
  assert {
    condition     = output.office_hours.purge == "cron(30 8 ? * MON-FRI *)"
    error_message = "The purge runs at 08:30 on weekdays, while the database runs."
  }

  # Decision 0033: staging's own Zitadel.
  assert {
    condition     = output.oidc_issuer == "https://auth.staging.example.ca" && output.zitadel.url == output.oidc_issuer
    error_message = "Staging's API trusts staging's own Zitadel, at auth.staging.<domain>."
  }
  assert {
    condition = (output.tasks.zitadel.cpu_architecture == "ARM64" &&
      output.tasks.zitadel.schedule.start == "cron(45 7 ? * MON-FRI *)" &&
    output.tasks.zitadel.schedule.stop == "cron(0 20 ? * MON-FRI *)")
    error_message = "Zitadel runs on Graviton, from 07:45 (before the API) to 20:00 on weekdays."
  }
  assert {
    condition     = contains(output.office_hours.databases, "writ-staging-zitadel") && contains(output.office_hours.services, "writ-staging-zitadel")
    error_message = "Zitadel and its database are off outside working hours, like the rest of staging."
  }
  assert {
    condition     = toset(keys(output.zitadel.run_task_commands)) == toset(["bootstrap_db", "init", "setup"])
    error_message = "The one-off tasks to start Zitadel are given."
  }
}

run "first_apply_before_an_image" {
  command = plan

  variables {
    api_desired_count = 0
  }

  assert {
    condition     = contains(keys(output.log_groups), "worker")
    error_message = "The worker is defined even before the first image."
  }
  assert {
    condition     = output.tasks.api.schedule.start_tasks == "0" && output.tasks.worker.schedule.start_tasks == "0"
    error_message = "Before the first image, working hours start no tasks either."
  }
}

# Decision 0081: setting web_url runs the web app on AWS at that host.
run "web_app_at_its_own_host" {
  command = plan

  variables {
    web_url            = "https://app.staging.example.ca"
    web_oidc_client_id = "123456789012345678"
  }

  assert {
    condition     = output.web.url == "https://app.staging.example.ca" && output.web.own_host
    error_message = "Staging serves the web app at web_url's own host."
  }
}
