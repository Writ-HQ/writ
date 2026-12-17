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
  # Decision 0082: always on, never stopped on a schedule.
  assert {
    condition = (output.office_hours == null && output.tasks.api.schedule == null &&
    output.tasks.worker.schedule == null && output.tasks.zitadel.schedule == null)
    error_message = "Staging is always on: no working hours, no service schedules."
  }

  # Decision 0033: staging's own Zitadel.
  assert {
    condition     = output.oidc_issuer == "https://auth.staging.example.ca" && output.zitadel.url == output.oidc_issuer
    error_message = "Staging's API trusts staging's own Zitadel, at auth.staging.<domain>."
  }
  assert {
    condition     = output.tasks.zitadel.cpu_architecture == "ARM64"
    error_message = "Zitadel runs on Graviton."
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
    condition     = output.tasks.api.schedule == null
    error_message = "With no working hours, nothing starts tasks by schedule before the first image."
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

# Decision 0083: the web app at the main domain, its first address sent there.
run "web_app_at_the_main_domain" {
  command = plan

  variables {
    web_url            = "https://www.example.ca"
    web_dns_external   = true
    web_redirect_hosts = ["app.staging.example.ca"]
    web_oidc_client_id = "123456789012345678"

    web_redirect_hosts_external = ["example.ca"]
  }

  assert {
    condition     = output.web.url == "https://www.example.ca" && output.web.redirect_hosts == tolist(["app.staging.example.ca", "example.ca"]) && output.web.dns.traffic.name == "www.example.ca"
    error_message = "Staging serves the web app at the main domain and says which DNS records to add."
  }
  assert {
    condition     = output.web.redirect_dns["example.ca"].traffic.name == "example.ca"
    error_message = "Staging sends the bare domain to the web app and says which records to add in its zone."
  }
}

# Decision 0091: the switch for workspaces' own sending domains reaches
# the module, not dropped by this root's type for mail.
run "mail_workspace_domains" {
  command = plan

  variables {
    web_url            = "https://app.staging.example.ca"
    web_oidc_client_id = "123456789012345678"
    mail = {
      from              = "mail@mail.staging.example.ca"
      identity          = "mail.staging.example.ca"
      configuration_set = "writ-staging"
      events_topic_arn  = "arn:aws:sns:ca-central-1:123456789012:writ-staging-ses-events"
      events_queue_url  = "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-ses-events"
      events_queue_arn  = "arn:aws:sqs:ca-central-1:123456789012:writ-staging-ses-events"
      workspace_domains = true
    }
  }

  assert {
    condition     = var.mail.workspace_domains
    error_message = "mail.workspace_domains is kept, for the module."
  }
}
