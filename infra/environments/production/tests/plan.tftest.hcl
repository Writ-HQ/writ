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
  domain_name         = "api.example.ca"
  base_domain         = "example.ca"
  route53_zone_id     = "Z0123456789ABCDEFGHIJ"
  budget_alert_emails = ["alerts@example.ca"]
  oidc_audience       = "123456789012345678"
  web_url             = "https://www.example.ca"
  web_redirect_hosts  = ["example.ca"]
  web_oidc_client_id  = "123456789012345678"
}

# Decision 0085: production beside staging in one account, at pilot size.
run "pilot_size" {
  command = plan

  assert {
    condition     = output.oidc_issuer == "https://auth.example.ca" && output.zitadel.url == output.oidc_issuer
    error_message = "Production's API trusts production's own Zitadel, at auth.<domain> (no environment in the name)."
  }
  assert {
    condition     = output.url == "https://api.example.ca" && output.web.url == "https://www.example.ca" && output.web.redirect_hosts == tolist(["example.ca"])
    error_message = "Production is at api., auth. and www.<domain>, with the bare domain sent to www."
  }
  assert {
    condition     = output.office_hours == null && output.tasks.api.schedule == null && output.tasks.worker.spot == false
    error_message = "Production is always on, with an on-demand worker."
  }
  assert {
    condition     = output.tasks.api.cpu_architecture == "X86_64"
    error_message = "Production stays on x86 until staging has run on Graviton for a few weeks."
  }
  assert {
    condition     = output.cost.redis_enabled && jsonencode(output.cost.budget_thresholds_usd) == jsonencode([150, 250, 350])
    error_message = "Production has rate limiting and its own budget alerts."
  }
  assert {
    condition     = output.nat.kind == "gateway"
    error_message = "Production uses NAT gateways, not staging's NAT instance."
  }
  assert {
    condition     = output.waf.mode == "block"
    error_message = "Production's firewall blocks."
  }
  assert {
    condition     = output.tasks.api.desired_count == 1 && output.tasks.web.desired_count == 1 && output.tasks.zitadel.desired_count == 1
    error_message = "At pilot size, one task of each."
  }
}

run "zitadel_mail_from_the_sending_domain" {
  command = plan

  variables {
    zitadel_mail_from = "no-reply@mail.example.ca"
  }

  assert {
    condition     = output.zitadel.smtp.from == "no-reply@mail.example.ca"
    error_message = "Zitadel sends from the address it is given, on the domain verified in SES."
  }
}

run "high_availability" {
  command = plan

  variables {
    high_availability = true
  }

  assert {
    condition     = output.tasks.api.desired_count == 2 && output.tasks.web.desired_count == 2 && output.tasks.zitadel.desired_count == 2
    error_message = "With high_availability, the API, web app and Zitadel run two tasks."
  }
}

# Decision 0091: the switch for workspaces' own sending domains reaches
# the module, not dropped by this root's type for mail.
run "mail_workspace_domains" {
  command = plan

  variables {
    web_url            = "https://app.example.ca"
    web_oidc_client_id = "123456789012345678"
    mail = {
      from              = "mail@mail.example.ca"
      identity          = "mail.example.ca"
      configuration_set = "writ-production"
      events_topic_arn  = "arn:aws:sns:ca-central-1:123456789012:writ-production-ses-events"
      events_queue_url  = "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-production-ses-events"
      events_queue_arn  = "arn:aws:sqs:ca-central-1:123456789012:writ-production-ses-events"
      workspace_domains = true
    }
  }

  assert {
    condition     = var.mail.workspace_domains
    error_message = "mail.workspace_domains is kept, for the module."
  }
}
