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
  environment         = "staging"
  vpc_cidr            = "10.20.0.0/16"
  domain_name         = "api.staging.example.ca"
  db_engine_version   = "18"
  db_roles_script     = "echo roles"
  github_repository   = "Example-Org/example"
  oidc_issuer         = "https://auth.example.ca"
  oidc_audience       = "writ-api"
  budget_alert_emails = ["alerts@example.ca"]
}

run "defaults" {
  command = plan

  assert {
    condition     = aws_lb_listener.https.protocol == "HTTPS" && aws_lb_listener.http.default_action[0].type == "redirect"
    error_message = "The load balancer must serve HTTPS and redirect HTTP."
  }
  assert {
    condition     = length(module.web) == 0 && length(module.worker) == 0
    error_message = "web and worker must be off by default."
  }
  assert {
    condition = (length(aws_elasticache_replication_group.redis) == 1 &&
      aws_elasticache_replication_group.redis[0].engine == "valkey" &&
      aws_elasticache_replication_group.redis[0].at_rest_encryption_enabled &&
      aws_elasticache_replication_group.redis[0].transit_encryption_enabled &&
    aws_elasticache_replication_group.redis[0].transit_encryption_mode == "required")
    error_message = "Redis is on by default, encrypted at rest and in transit."
  }
  assert {
    condition     = length(local.execution_secrets.app) == 3
    error_message = "With Redis on, the API's execution role reads the database, erasure key and Redis secrets."
  }
  assert {
    condition     = local.api_environment.TRUSTED_PROXY_HOPS == "1" && contains(keys(local.api_secrets), "REDIS_URL") && !contains(keys(local.api_environment), "REDIS_URL")
    error_message = "The API trusts the load balancer and gets REDIS_URL as a secret, never in plain text."
  }
  assert {
    condition     = alltrue([for r in aws_vpc_security_group_ingress_rule.redis_from_tasks : r.cidr_ipv4 == null])
    error_message = "Redis accepts connections only from the tasks' security group."
  }
  assert {
    condition     = !contains(keys(local.api_environment), "WEB_URL")
    error_message = "Without web_url, the API allows no browser origin."
  }
  assert {
    condition = (aws_scheduler_schedule.purge.state == "ENABLED" &&
      aws_scheduler_schedule.purge.schedule_expression_timezone == "America/Toronto" &&
      aws_scheduler_schedule.purge.target[0].ecs_parameters[0].task_definition_arn == "arn:aws:ecs:ca-central-1:123456789012:task-definition/writ-staging-purge" &&
    aws_scheduler_schedule.purge.target[0].ecs_parameters[0].network_configuration[0].assign_public_ip == false)
    error_message = "The purge runs daily on Toronto's clock, from the latest revision, in the private subnets."
  }
  assert {
    condition     = length(local.execution_secrets.purge) == 2 && module.purge.family == "writ-staging-purge"
    error_message = "The purge has its own execution role, which reads the writ_owner URL and the erasure key."
  }
  assert {
    condition = (contains(keys(local.api_secrets), "ERASURE_KEY") &&
      contains(keys(local.worker_secrets), "ERASURE_KEY") &&
    contains(keys(local.purge_secrets), "ERASURE_KEY"))
    error_message = "The API, the worker and the purge all get ERASURE_KEY, which they need to start."
  }
  assert {
    condition     = aws_secretsmanager_secret.erasure_key.name == "writ/staging/app/erasure-key" && aws_secretsmanager_secret.erasure_key.recovery_window_in_days == 30
    error_message = "The erasure key is a secret of its own, kept 30 days after deletion."
  }
  assert {
    condition     = toset([for s in aws_sns_topic_subscription.alarms : s.endpoint]) == toset(["alerts@example.ca"])
    error_message = "Without alarm_emails, alarms go to the budget addresses."
  }
  assert {
    condition     = length(aws_cloudwatch_metric_alarm.worker_errors) == 0
    error_message = "No worker alarm while the worker is off."
  }
  assert {
    condition     = length(aws_lb_target_group.web) == 0 && length(aws_lb_listener_rule.api) == 0
    error_message = "While web is off, the API is the only target."
  }
  assert {
    condition     = toset([for n in aws_budgets_budget.monthly.notification : n.threshold]) == toset([50, 100, 150])
    error_message = "Budget alerts must be at 50, 100 and 150 USD."
  }
  assert {
    condition     = alltrue([for r in aws_ecr_repository.this : r.image_tag_mutability == "IMMUTABLE"]) && length(aws_ecr_repository.this) == 2
    error_message = "There are two repositories and their tags are immutable."
  }
  assert {
    condition     = length(aws_route53_record.alb) == 0 && length(aws_route53_record.certificate_validation) == 0
    error_message = "Without a hosted zone, no DNS records are created."
  }
  assert {
    condition     = alltrue([for k, r in aws_vpc_security_group_ingress_rule.tasks_from_alb : r.cidr_ipv4 == null])
    error_message = "Tasks accept traffic only from the load balancer's security group."
  }
  assert {
    condition     = aws_secretsmanager_secret.db["app-url"].name == "writ/staging/database/app-url"
    error_message = "Secrets are named by project and environment."
  }
  assert {
    condition = (aws_s3_bucket.files.bucket == "writ-staging-files-123456789012" &&
      aws_s3_bucket_public_access_block.files.block_public_acls && aws_s3_bucket_public_access_block.files.block_public_policy &&
      aws_s3_bucket_public_access_block.files.ignore_public_acls && aws_s3_bucket_public_access_block.files.restrict_public_buckets &&
    aws_s3_bucket_ownership_controls.files.rule[0].object_ownership == "BucketOwnerEnforced")
    error_message = "The files bucket is private: no public access and no ACLs."
  }
  assert {
    condition     = one([for r in aws_s3_bucket_server_side_encryption_configuration.files.rule : one(r.apply_server_side_encryption_by_default).sse_algorithm]) == "AES256"
    error_message = "Files are encrypted at rest."
  }
  assert {
    condition = ({ for r in aws_s3_bucket_lifecycle_configuration.files.rule : r.id => one(r.expiration).days } ==
    { exports = 2, imports = 45, everything = 45 })
    error_message = "The bucket removes exports after 2 days and everything else after 45, as a backstop."
  }
  assert {
    condition = (local.api_environment.FILES_BUCKET == "writ-staging-files-123456789012" &&
      local.worker_environment.FILES_BUCKET == "writ-staging-files-123456789012" &&
      local.api_environment.FILES_REGION == "ca-central-1" &&
    !contains(keys(local.api_environment), "FILES_DIR"))
    error_message = "The API and the worker keep files in the bucket, in Canada."
  }
  assert {
    condition     = keys(aws_iam_role_policy.files_access) == ["api", "purge"]
    error_message = "With the worker off, the API and the purge get access to the files."
  }
  assert {
    condition     = local.files_access.purge == ["s3:DeleteObject"] && !contains(local.files_access.api, "s3:ListBucket")
    error_message = "The purge only deletes (and lists, to delete a tenant's folders); the API cannot list."
  }
}

run "web_worker_and_route53_on" {
  command = plan

  variables {
    web_enabled     = true
    worker_enabled  = true
    route53_zone_id = "Z0123456789ABCDEFGHIJ"
  }

  assert {
    condition     = length(module.web) == 1 && length(module.worker) == 1
    error_message = "web and worker are created when switched on."
  }
  assert {
    condition     = length(aws_cloudwatch_metric_alarm.worker_errors) == 1 && length(aws_cloudwatch_metric_alarm.worker_not_running) == 1
    error_message = "A running worker has alarms for failed jobs and for not running."
  }
  assert {
    condition     = !contains(keys(local.worker_environment), "REDIS_URL") && local.worker_environment.PUBLIC_API_URL == "https://api.staging.example.ca"
    error_message = "The worker links to the API and does not use Redis."
  }
  assert {
    condition     = contains(flatten([for c in aws_lb_listener_rule.api[0].condition : [for p in c.path_pattern : tolist(p.values)]]), "/v1/*")
    error_message = "With web on, /v1/* goes to the API."
  }
  assert {
    condition     = length(aws_route53_record.alb) == 1
    error_message = "With a hosted zone, the domain is pointed at the load balancer."
  }
  assert {
    condition     = keys(aws_iam_role_policy.files_access) == ["api", "purge", "worker"]
    error_message = "A running worker gets access to the files."
  }
}

run "production_shape" {
  command = plan

  variables {
    environment                 = "production"
    vpc_cidr                    = "10.30.0.0/16"
    create_github_oidc_provider = false
  }

  assert {
    condition     = aws_ecs_cluster.this.name == "writ-production" && aws_lb.this.name == "writ-production"
    error_message = "A second environment gets its own names from the environment input."
  }
}

run "identity_provider_must_be_https" {
  command = plan

  variables {
    oidc_issuer = "http://auth.example.ca"
  }

  expect_failures = [var.oidc_issuer]
}

run "mail_on" {
  command = plan

  variables {
    worker_enabled = true
    web_url        = "https://app.staging.example.ca"
    mail = {
      from              = "mail@mail.staging.example.ca"
      identity          = "mail.staging.example.ca"
      configuration_set = "writ-staging"
      events_topic_arn  = "arn:aws:sns:ca-central-1:123456789012:writ-staging-ses-events"
      events_queue_url  = "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-ses-events"
      events_queue_arn  = "arn:aws:sqs:ca-central-1:123456789012:writ-staging-ses-events"
    }
  }

  assert {
    condition     = length(aws_iam_role_policy.worker_mail) == 1
    error_message = "With mail on, the worker may send and read SES's events."
  }
  assert {
    condition = toset(data.aws_iam_policy_document.worker_mail[0].statement[0].resources) == toset([
      "arn:aws:ses:ca-central-1:123456789012:identity/mail.staging.example.ca",
      "arn:aws:ses:ca-central-1:123456789012:configuration-set/writ-staging",
    ])
    error_message = "Sending is limited to the identity and the configuration set."
  }
  assert {
    condition     = toset(data.aws_iam_policy_document.worker_mail[0].statement[1].actions) == toset(["sqs:ReceiveMessage", "sqs:DeleteMessage"])
    error_message = "The worker only reads and deletes SES's events."
  }
  assert {
    condition = (local.worker_mail_environment.SES_REGION == "ca-central-1" &&
      local.worker_environment.PUBLIC_API_URL == "https://api.staging.example.ca" &&
    local.worker_environment.WEB_URL == "https://app.staging.example.ca")
    error_message = "The worker sends from ca-central-1 with links to the API and the web app."
  }
}

run "mail_off_by_default" {
  command = plan

  variables {
    worker_enabled = true
  }

  assert {
    condition     = length(aws_iam_role_policy.worker_mail) == 0 && length(local.worker_mail_environment) == 0
    error_message = "Without mail, the worker has no mail settings or permissions."
  }
}

run "mail_must_stay_in_canada" {
  command = plan

  variables {
    mail = {
      from              = "mail@mail.staging.example.ca"
      identity          = "mail.staging.example.ca"
      configuration_set = "writ-staging"
      events_topic_arn  = "arn:aws:sns:us-east-1:123456789012:writ-staging-ses-events"
      events_queue_url  = "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-ses-events"
      events_queue_arn  = "arn:aws:sqs:ca-central-1:123456789012:writ-staging-ses-events"
    }
  }

  expect_failures = [var.mail]
}

run "redis_off" {
  command = plan

  variables {
    redis_enabled = false
  }

  assert {
    condition     = length(aws_elasticache_replication_group.redis) == 0 && !contains(keys(local.api_secrets), "REDIS_URL")
    error_message = "With Redis off, there is no cluster and no REDIS_URL."
  }
  assert {
    condition     = length(local.execution_secrets.app) == 2
    error_message = "With Redis off, the API reads only its database and erasure key secrets."
  }
}

run "public_pages" {
  command = plan

  variables {
    web_url      = "https://app.staging.example.ca"
    alarm_emails = ["oncall@example.ca"]
  }

  assert {
    condition     = local.api_environment.WEB_URL == "https://app.staging.example.ca" && output.public_api_url == "https://api.staging.example.ca"
    error_message = "The API allows the web app's origin, and the web app is told the API's address."
  }
  assert {
    condition     = toset([for s in aws_sns_topic_subscription.alarms : s.endpoint]) == toset(["oncall@example.ca"])
    error_message = "alarm_emails replace the budget addresses for alarms."
  }
}

run "web_url_must_be_an_origin" {
  command = plan

  variables {
    web_url = "https://app.staging.example.ca/en/"
  }

  expect_failures = [var.web_url]
}

run "mail_needs_web_url" {
  command = plan

  variables {
    mail = {
      from              = "mail@mail.staging.example.ca"
      identity          = "mail.staging.example.ca"
      configuration_set = "writ-staging"
      events_topic_arn  = "arn:aws:sns:ca-central-1:123456789012:writ-staging-ses-events"
      events_queue_url  = "https://sqs.ca-central-1.amazonaws.com/123456789012/writ-staging-ses-events"
      events_queue_arn  = "arn:aws:sqs:ca-central-1:123456789012:writ-staging-ses-events"
    }
  }

  expect_failures = [var.mail]
}

run "files_backstop_outlasts_retention" {
  command = plan

  variables {
    files_import_expiry_days = 30
  }

  expect_failures = [var.files_import_expiry_days]
}

run "purge_paused" {
  command = plan

  variables {
    purge_schedule_enabled = false
  }

  assert {
    condition     = aws_scheduler_schedule.purge.state == "DISABLED"
    error_message = "The purge can be paused."
  }
}
