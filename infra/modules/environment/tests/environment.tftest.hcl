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
    condition = (module.geodata.family == "writ-staging-geodata" &&
      jsonencode(module.geodata.containers[0].entryPoint) == jsonencode(["/geodata"]) &&
      jsonencode([for s in module.geodata.containers[0].secrets : s.name]) == jsonencode(["DATABASE_URL"]) &&
      length(local.execution_secrets.migrate) == 1 &&
    endswith(local.task_role_arns.geodata, ":role/writ-staging-geodata-task"))
    error_message = "The map data loader runs /geodata as writ_owner, with the migration's execution role, which reads that URL alone, and the deploy role may pass its task role."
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
    condition = (one(one(aws_guardduty_malware_protection_plan.files.protected_resource).s3_bucket).bucket_name == aws_s3_bucket.files.bucket &&
      one(one(aws_guardduty_malware_protection_plan.files.protected_resource).s3_bucket).object_prefixes != null &&
      toset(one(one(aws_guardduty_malware_protection_plan.files.protected_resource).s3_bucket).object_prefixes) == toset(["tenants/"]) &&
    one(one(aws_guardduty_malware_protection_plan.files.actions).tagging).status == "ENABLED")
    error_message = "GuardDuty scans every file under tenants/ and tags it with the result (decision 0036)."
  }
  assert {
    condition = (jsondecode(aws_cloudwatch_event_rule.scan_results.event_pattern).detail.s3ObjectDetails.bucketName == [aws_s3_bucket.files.bucket] &&
    aws_sqs_queue.scan_results.sqs_managed_sse_enabled && aws_sqs_queue.scan_results_dead.sqs_managed_sse_enabled)
    error_message = "Scan results for the files bucket go to an encrypted queue with a dead-letter queue."
  }
  assert {
    condition     = contains(keys(local.worker_environment), "SCAN_RESULTS_QUEUE_URL") && !contains(keys(local.api_environment), "SCAN_RESULTS_QUEUE_URL")
    error_message = "The worker reads the scan results; the API does not."
  }
  assert {
    condition     = contains([for s in data.aws_iam_policy_document.files_bucket.statement : s.sid], "OnlyScannedDocuments")
    error_message = "The bucket refuses to serve a document GuardDuty has not tagged clean."
  }
  assert {
    condition = ({ for r in aws_s3_bucket_lifecycle_configuration.files.rule : r.id => one(r.expiration).days if length(r.expiration) > 0 } ==
    { exports = 2, imports = 45, mail = 35 })
    error_message = "The bucket removes exports after 2 days, imports after 45 and forwarded email after 35, as a backstop, and pictures (kept while a post has them) never."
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
  assert {
    condition = (length(one([for r in aws_s3_bucket_lifecycle_configuration.files.rule : r if r.id == "everything"]).expiration) == 0 &&
      contains(local.files_access.worker, "s3:GetObject") && contains(local.files_access.api, "s3:PutObject") &&
    contains(local.files_access.api, "s3:GetObject"))
    error_message = "No rule removes pictures in use; the API writes and signs links to them, and the worker signs Meta's links."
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

# Production keeps its settings (issue #81): NAT gateways, x86 tasks,
# on-demand Fargate, always on, the purge at night.
run "production_keeps_its_settings" {
  command = plan

  variables {
    environment                 = "production"
    vpc_cidr                    = "10.30.0.0/16"
    create_github_oidc_provider = false
    single_nat_gateway          = false
    web_enabled                 = true
    worker_enabled              = true
  }

  assert {
    condition     = output.nat.kind == "gateway" && length(module.network.nat_public_ips) == 2 && module.network.nat_instance_id == null
    error_message = "Production keeps a NAT gateway per zone, and no NAT instance."
  }
  assert {
    condition = alltrue([for m in [module.api, module.web[0], module.worker[0], module.migrate, module.purge, module.bootstrap_roles] :
    m.cpu_architecture == "X86_64"])
    error_message = "Production's tasks stay x86."
  }
  assert {
    condition     = length(aws_ecs_cluster_capacity_providers.this) == 0 && !module.worker[0].spot
    error_message = "Production's worker stays on on-demand Fargate."
  }
  assert {
    condition = (output.office_hours == null && !module.api.scheduled && !module.web[0].scheduled && !module.worker[0].scheduled &&
      length(aws_scheduler_schedule.database) == 0 && length(aws_cloudwatch_alarm_mute_rule.office_hours) == 0 &&
    length(aws_scheduler_schedule_group.office_hours) == 0)
    error_message = "Production runs all the time: no service or database schedules, no muted alarms."
  }
  assert {
    condition     = aws_scheduler_schedule.purge.schedule_expression == "cron(30 3 * * ? *)" && aws_scheduler_schedule.purge.schedule_expression_timezone == "America/Toronto"
    error_message = "Production's purge stays at 03:30 Toronto time."
  }
  assert {
    condition     = module.database.backup_window == "07:00-08:00" && module.database.maintenance_window == "sun:08:30-sun:09:30"
    error_message = "Production's backups and maintenance stay in the small hours."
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
    condition = (toset(data.aws_iam_policy_document.worker_mail[0].statement[0].resources) == toset([
      "arn:aws:ses:ca-central-1:123456789012:identity/mail.staging.example.ca",
      ]) && toset(data.aws_iam_policy_document.worker_mail[0].statement[1].resources) == toset([
      "arn:aws:ses:ca-central-1:123456789012:configuration-set/writ-staging",
    ]))
    error_message = "Sending is limited to the identity and the configuration set."
  }
  assert {
    condition     = toset(data.aws_iam_policy_document.worker_mail[0].statement[1].actions) == toset(["ses:SendEmail", "ses:SendRawEmail"])
    error_message = "Without workspace domains, the configuration set is only sent through."
  }
  assert {
    condition     = toset(data.aws_iam_policy_document.worker_mail[0].statement[2].actions) == toset(["sqs:ReceiveMessage", "sqs:DeleteMessage"])
    error_message = "The worker only reads and deletes SES's events."
  }
  assert {
    condition     = length(data.aws_iam_policy_document.worker_mail[0].statement) == 3 && local.worker_mail_environment.SENDING_DOMAINS == "false" && local.api_mail_environment.SENDING_DOMAINS == "false"
    error_message = "Workspaces' sending domains are off unless asked for."
  }
  assert {
    condition = (local.worker_mail_environment.SES_REGION == "ca-central-1" &&
      local.worker_environment.PUBLIC_API_URL == "https://api.staging.example.ca" &&
    local.worker_environment.WEB_URL == "https://app.staging.example.ca")
    error_message = "The worker sends from ca-central-1 with links to the API and the web app."
  }
  assert {
    condition     = local.worker_mail_environment.MAIL_TRACK_CLICKS == "false" && local.api_mail_environment.MAIL_TRACK_CLICKS == "false"
    error_message = "Click tracking is off unless it is asked for."
  }
}

run "mail_click_tracking_on" {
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
      track_clicks      = true
    }
  }

  assert {
    condition     = local.worker_mail_environment.MAIL_TRACK_CLICKS == "true" && local.api_mail_environment.MAIL_TRACK_CLICKS == "true"
    error_message = "track_clicks reaches the worker and the API."
  }
}

run "mail_workspace_domains" {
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
      workspace_domains = true
    }
  }

  assert {
    condition     = local.worker_mail_environment.SENDING_DOMAINS == "true" && local.api_mail_environment.SENDING_DOMAINS == "true"
    error_message = "workspace_domains reaches the worker and the API."
  }
  assert {
    condition     = length(data.aws_iam_policy_document.worker_mail[0].statement) == 5
    error_message = "Workspace domains add making and working tagged identities."
  }
  assert {
    condition = alltrue([
      for st in data.aws_iam_policy_document.worker_mail[0].statement : (
        st.sid != "WorkWorkspaceIdentities" || anytrue([
          for c in st.condition : c.variable == "aws:ResourceTag/writ-environment" && c.values == tolist([var.environment])
        ])
      )
    ])
    error_message = "Workspace identities are reached only when tagged with this environment."
  }
  assert {
    condition = alltrue([
      for st in data.aws_iam_policy_document.worker_mail[0].statement : (
        st.sid != "MakeWorkspaceIdentities" || (
          anytrue([for c in st.condition : c.variable == "aws:RequestTag/writ-environment" && c.values == tolist([var.environment])]) &&
          anytrue([for c in st.condition : c.test == "Null" && c.variable == "aws:ResourceTag/writ-environment" && c.values == tolist(["true"])])
        )
      )
    ])
    error_message = "Only untagged identities are tagged, and only with this environment."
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

run "sentry_off_by_default" {
  command = plan

  assert {
    condition = (length(aws_secretsmanager_secret.sentry_dsn) == 0 &&
      !contains(keys(local.api_secrets), "SENTRY_DSN") &&
    !contains(keys(local.worker_secrets), "SENTRY_DSN"))
    error_message = "Without sentry_enabled there is no DSN secret and nothing is reported."
  }
}

run "sentry_on" {
  command = plan

  variables {
    sentry_enabled = true
    web_enabled    = true
    worker_enabled = true
  }

  assert {
    condition = (aws_secretsmanager_secret.sentry_dsn[0].name == "writ/staging/app/sentry-dsn" &&
      contains(keys(local.api_secrets), "SENTRY_DSN") &&
      contains(keys(local.worker_secrets), "SENTRY_DSN") &&
    contains(keys(local.sentry_secrets), "SENTRY_DSN"))
    error_message = "The API, the worker and the web app get SENTRY_DSN as a secret."
  }
  assert {
    condition = (!contains(keys(local.api_environment), "SENTRY_DSN") &&
      local.worker_environment.SENTRY_ENVIRONMENT == "staging" &&
    local.sentry_environment.SENTRY_ENVIRONMENT == "staging")
    error_message = "The DSN is never in plain text, and reports name the environment."
  }
  assert {
    # The database URL, the erasure key, Redis, the DSN, and the web app's
    # session secret (decision 0081).
    condition     = length(local.execution_secrets.app) == 5
    error_message = "The app execution role can read the DSN secret."
  }
}

run "meta_and_webhooks_off_by_default" {
  command = plan

  assert {
    condition = (length(aws_secretsmanager_secret.meta) == 0 &&
      length(aws_secretsmanager_secret.webhook_secret_key) == 0 &&
      !contains(keys(local.api_environment), "META_APP_ID") &&
      !contains(keys(local.api_secrets), "SOCIAL_TOKEN_KEY") &&
    !contains(keys(local.api_secrets), "WEBHOOK_SECRET_KEY"))
    error_message = "Without meta and webhooks_enabled there are no secrets to fill, and nothing turns them on."
  }
}

run "own_sign_in_off_by_default" {
  command = plan

  assert {
    condition = (length(aws_secretsmanager_secret.signin) == 0 &&
      length([for k in keys(local.api_secrets) : k if startswith(k, "SIGNIN_") || startswith(k, "OIDC_")]) == 0 &&
      !contains(keys(local.api_environment), "SIGNIN_PASSKEY_DOMAIN") &&
    !contains(keys(local.api_environment), "OIDC_REQUIRE_MFA"))
    error_message = "Without own_sign_in_enabled there are no sign-in secrets, and the API does not run Writ's own sign-in."
  }
}

run "own_sign_in_on" {
  command = plan

  variables {
    own_sign_in_enabled   = true
    signin_passkey_domain = "staging.example.org"
    web_url               = "https://staging.example.org"
    web_enabled           = true
  }

  assert {
    condition = (aws_secretsmanager_secret.signin["zitadel-token"].name == "writ/staging/app/signin-zitadel-token" &&
      aws_secretsmanager_secret.signin["state-key"].name == "writ/staging/app/signin-state-key" &&
    aws_secretsmanager_secret.signin["client-key"].name == "writ/staging/app/signin-client-key")
    error_message = "Each sign-in setting has its own empty secret for a person to fill."
  }
  assert {
    condition = (alltrue([for k in ["SIGNIN_ZITADEL_TOKEN", "SIGNIN_STATE_KEY", "SIGNIN_CLIENT_KEY"] : contains(keys(local.api_secrets), k)]) &&
      [for k in keys(local.worker_secrets) : k if startswith(k, "SIGNIN_")] == ["SIGNIN_STATE_KEY"] &&
    local.api_environment.SIGNIN_PASSKEY_DOMAIN == "staging.example.org")
    error_message = "The API, and only the API, gets the Zitadel token; the worker gets the state key alone, for reset links."
  }
  assert {
    condition     = length(local.signin_web_secrets) == 1 && contains(keys(local.signin_web_secrets), "SIGNIN_CLIENT_KEY")
    error_message = "The web app gets the client key alone."
  }
  assert {
    condition = (aws_secretsmanager_secret.signin["introspection-client-secret"].name == "writ/staging/app/signin-introspection-client-secret" &&
      alltrue([for k in ["OIDC_INTROSPECTION_CLIENT_ID", "OIDC_INTROSPECTION_CLIENT_SECRET"] : contains(keys(local.api_secrets), k)]) &&
      length([for k in keys(local.worker_secrets) : k if startswith(k, "OIDC_")]) == 0 &&
    local.api_environment.OIDC_REQUIRE_MFA == "true" && local.api_environment.OIDC_MFA_METHODS == "mfa")
    error_message = "The API asks Zitadel about each token and requires the second step itself (decision 0069); the worker never gets the introspection secret."
  }
}

run "own_sign_in_needs_web_url" {
  command = plan

  variables {
    own_sign_in_enabled = true
    web_url             = null
  }

  expect_failures = [aws_secretsmanager_secret.signin]
}

run "error_reports_off_by_default" {
  command = plan

  assert {
    condition     = length(aws_secretsmanager_secret.error_report_key) == 0 && !contains(keys(local.api_secrets), "ERROR_REPORT_KEY")
    error_message = "Without error_reports_enabled there is no key to fill, and the API takes no reports from the web app."
  }
}

run "error_reports_on" {
  command = plan

  variables {
    error_reports_enabled = true
    web_enabled           = true
  }

  assert {
    condition     = aws_secretsmanager_secret.error_report_key[0].name == "writ/staging/app/error-report-key"
    error_message = "The key has its own empty secret for a person to fill."
  }
  assert {
    condition = (contains(keys(local.api_secrets), "ERROR_REPORT_KEY") &&
      length(local.error_reports_secrets) == 1 &&
    !contains(keys(local.worker_secrets), "ERROR_REPORT_KEY"))
    error_message = "The API and the web app share the key; the worker, which reports to the database itself, does not get it."
  }
}

run "meta_and_webhooks_on" {
  command = plan

  variables {
    meta             = { app_id = "123456789012345", graph_version = "v27.0" }
    webhooks_enabled = true
    web_enabled      = true
    worker_enabled   = true
  }

  assert {
    condition = (aws_secretsmanager_secret.meta["app-secret"].name == "writ/staging/app/meta-app-secret" &&
      aws_secretsmanager_secret.meta["social-token-key"].name == "writ/staging/app/meta-social-token-key" &&
    aws_secretsmanager_secret.webhook_secret_key[0].name == "writ/staging/app/webhook-secret-key")
    error_message = "Each setting has its own empty secret for a person to fill."
  }
  assert {
    condition = alltrue([for k in ["META_APP_SECRET", "META_VERIFY_TOKEN", "SOCIAL_TOKEN_KEY", "WEBHOOK_SECRET_KEY"] :
    contains(keys(local.api_secrets), k) && contains(keys(local.worker_secrets), k)])
    error_message = "The API and the worker get the same Meta secrets and webhook key: the worker unseals what the API sealed."
  }
  assert {
    condition = (local.api_environment.META_APP_ID == "123456789012345" &&
      local.worker_environment.META_APP_ID == "123456789012345" &&
      local.api_environment.META_GRAPH_VERSION == "v27.0" &&
      local.web_meta_environment.META_APP_ID == "123456789012345" &&
      local.web_meta_environment.META_INSTAGRAM == "true" &&
    !contains(keys(local.api_environment), "META_APP_SECRET"))
    error_message = "The app id (the same for the web app's login) and version are plain settings; the secrets never are."
  }
  assert {
    # Plus the web app's session secret (decision 0081).
    condition     = length(local.execution_secrets.app) == 8
    error_message = "The app execution role can read the three Meta secrets and the webhook key, beside the database URL, the erasure key and Redis."
  }
}

run "meta_facebook_only" {
  command = plan

  variables {
    meta = { app_id = "123456789012345", instagram = false }
  }

  assert {
    condition     = local.web_meta_environment.META_INSTAGRAM == "false"
    error_message = "The web app offers only Facebook Pages while Meta has approved nothing more."
  }
}

run "meta_app_id_is_a_number" {
  command = plan

  variables {
    meta = { app_id = "not-an-id" }
  }

  expect_failures = [var.meta]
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

run "inbound_on" {
  command = plan

  variables {
    worker_enabled = true
    inbound = {
      domain = "cases.staging.example.ca"
    }
  }

  assert {
    condition = (length(aws_ses_receipt_rule.inbound) == 1 &&
      aws_ses_receipt_rule.inbound[0].recipients == toset(["cases.staging.example.ca"]) &&
    aws_ses_receipt_rule.inbound[0].tls_policy == "Require" && aws_ses_receipt_rule.inbound[0].scan_enabled)
    error_message = "SES receives for the domain only, over TLS, scanning each message."
  }
  assert {
    condition     = one(aws_s3_bucket_lifecycle_configuration.inbound[0].rule).expiration[0].days == 1
    error_message = "The inbound bucket forgets every message after a day."
  }
  assert {
    condition     = aws_sqs_queue.inbound[0].sqs_managed_sse_enabled && !aws_sns_topic_subscription.inbound[0].raw_message_delivery
    error_message = "The queue is encrypted and gets SNS's signed envelope."
  }
  assert {
    condition = (local.api_environment.INBOUND_DOMAIN == "cases.staging.example.ca" && !contains(keys(local.api_environment), "INBOUND_BUCKET") &&
    local.worker_environment.INBOUND_DOMAIN == "cases.staging.example.ca")
    error_message = "The API and the worker know the domain."
  }
  assert {
    condition = (toset(data.aws_iam_policy_document.worker_inbound[0].statement[0].actions) == toset(["sqs:ReceiveMessage", "sqs:DeleteMessage"]) &&
    toset(data.aws_iam_policy_document.worker_inbound[0].statement[1].actions) == toset(["s3:GetObject", "s3:DeleteObject"]))
    error_message = "The worker only reads and deletes."
  }
  assert {
    condition     = length(aws_cloudwatch_metric_alarm.inbound_dead) == 1
    error_message = "A message that cannot be handled raises an alarm."
  }
}

run "inbound_off_by_default" {
  command = plan

  variables {
    worker_enabled = true
  }

  assert {
    condition = (length(aws_ses_receipt_rule.inbound) == 0 && length(aws_s3_bucket.inbound) == 0 &&
    length(local.api_inbound_environment) == 0 && length(local.worker_inbound_environment) == 0)
    error_message = "Without inbound, nothing receives mail."
  }
}

run "inbound_needs_the_worker" {
  command = plan

  variables {
    worker_enabled = false
    inbound = {
      domain = "cases.staging.example.ca"
    }
  }

  expect_failures = [var.inbound]
}

run "inbound_domain_must_be_a_domain" {
  command = plan

  variables {
    worker_enabled = true
    inbound = {
      domain = "Not A Domain"
    }
  }

  expect_failures = [var.inbound]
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

# --- Access logs, firewall and service alarms (issue #80) ----------------------

run "alb_access_logs" {
  command = plan

  # Known at plan time, so that the bucket policy and the load balancer's
  # settings can be read.
  override_resource {
    target          = aws_s3_bucket.alb_logs
    override_during = plan
    values = {
      id  = "writ-staging-alb-logs-123456789012"
      arn = "arn:aws:s3:::writ-staging-alb-logs-123456789012"
    }
  }

  assert {
    condition     = aws_s3_bucket.alb_logs.bucket == "writ-staging-alb-logs-123456789012"
    error_message = "The access log bucket is named by environment and account."
  }
  assert {
    condition = (aws_s3_bucket_public_access_block.alb_logs.block_public_acls && aws_s3_bucket_public_access_block.alb_logs.block_public_policy &&
      aws_s3_bucket_public_access_block.alb_logs.ignore_public_acls && aws_s3_bucket_public_access_block.alb_logs.restrict_public_buckets &&
    aws_s3_bucket_ownership_controls.alb_logs.rule[0].object_ownership == "BucketOwnerEnforced")
    error_message = "The access log bucket is private: no public access and no ACLs."
  }
  assert {
    condition     = one([for r in aws_s3_bucket_server_side_encryption_configuration.alb_logs.rule : one(r.apply_server_side_encryption_by_default).sse_algorithm]) == "AES256"
    error_message = "Access logs are encrypted with SSE-S3, the only encryption ELB access logs support."
  }
  assert {
    condition = ({ for r in aws_s3_bucket_lifecycle_configuration.alb_logs.rule : r.id => one(r.expiration).days } == { expire = 90 } &&
    one(aws_s3_bucket_lifecycle_configuration.alb_logs.rule).status == "Enabled")
    error_message = "Access logs, which hold client IP addresses, are deleted after 90 days."
  }
  assert {
    condition = (aws_lb.this.access_logs[0].enabled &&
      aws_lb.this.access_logs[0].bucket == "writ-staging-alb-logs-123456789012" &&
    aws_lb.this.access_logs[0].prefix == "alb")
    error_message = "The load balancer writes its access logs to the bucket, under alb/."
  }
  assert {
    condition = (data.aws_iam_policy_document.alb_logs.statement[0].effect == "Allow" &&
      data.aws_iam_policy_document.alb_logs.statement[0].actions == toset(["s3:PutObject"]) &&
      one(data.aws_iam_policy_document.alb_logs.statement[0].principals).type == "Service" &&
      one(data.aws_iam_policy_document.alb_logs.statement[0].principals).identifiers == toset(["logdelivery.elasticloadbalancing.amazonaws.com"]) &&
    data.aws_iam_policy_document.alb_logs.statement[0].resources == toset(["arn:aws:s3:::writ-staging-alb-logs-123456789012/alb/AWSLogs/123456789012/*"]))
    error_message = "Only ELB log delivery may write, only PutObject, only under this account's folder."
  }
  assert {
    condition = (one(data.aws_iam_policy_document.alb_logs.statement[0].condition).test == "ArnLike" &&
      one(data.aws_iam_policy_document.alb_logs.statement[0].condition).variable == "aws:SourceArn" &&
    toset(one(data.aws_iam_policy_document.alb_logs.statement[0].condition).values) == toset(["arn:aws:elasticloadbalancing:ca-central-1:123456789012:loadbalancer/*"]))
    error_message = "Log delivery is limited to load balancers in this account and region."
  }
  assert {
    condition = (data.aws_iam_policy_document.alb_logs.statement[1].effect == "Deny" &&
      one(data.aws_iam_policy_document.alb_logs.statement[1].condition).variable == "aws:SecureTransport" &&
    toset(one(data.aws_iam_policy_document.alb_logs.statement[1].condition).values) == toset(["false"]))
    error_message = "The access log bucket refuses anything but TLS."
  }
}

run "alb_access_logs_retention_is_bounded" {
  command = plan

  variables {
    alb_access_logs_retention_days = 400
  }

  expect_failures = [var.alb_access_logs_retention_days]
}

run "waf_blocks_by_default" {
  command = plan

  assert {
    condition = (length(aws_wafv2_web_acl.this) == 1 && aws_wafv2_web_acl.this[0].scope == "REGIONAL" &&
    length(one(aws_wafv2_web_acl.this[0].default_action).allow) == 1)
    error_message = "A regional web ACL allows what no rule matches."
  }
  assert {
    condition     = length(aws_wafv2_web_acl_association.alb) == 1
    error_message = "The web ACL is associated with the load balancer."
  }
  assert {
    condition = ({ for r in aws_wafv2_web_acl.this[0].rule : r.name => r.priority } == {
      RateLimit              = 0
      AmazonIpReputationList = 10
      KnownBadInputs         = 20
      CommonRuleSet          = 30
      SQLiRuleSet            = 40
      OversizeBody           = 50
      NoUserAgent            = 60
    })
    error_message = "The rules run in order: rate, reputation, bad inputs, core, SQL injection, then the two label rules after the core rule set."
  }
  assert {
    condition = ({ for r in aws_wafv2_web_acl.this[0].rule : r.name => one(one(r.statement).managed_rule_group_statement).name if length(one(r.statement).managed_rule_group_statement) > 0 } == {
      AmazonIpReputationList = "AWSManagedRulesAmazonIpReputationList"
      KnownBadInputs         = "AWSManagedRulesKnownBadInputsRuleSet"
      CommonRuleSet          = "AWSManagedRulesCommonRuleSet"
      SQLiRuleSet            = "AWSManagedRulesSQLiRuleSet"
    })
    error_message = "The four AWS managed rule groups are used."
  }
  assert {
    condition = (alltrue([for r in aws_wafv2_web_acl.this[0].rule : length(one(r.override_action).none) == 1 if length(r.override_action) > 0]) &&
    alltrue([for r in aws_wafv2_web_acl.this[0].rule : length(one(r.action).block) == 1 && length(one(r.action).count) == 0 if length(r.action) > 0]))
    error_message = "In block mode, the rule groups keep their own actions and the other rules block."
  }
  assert {
    condition = one([for r in aws_wafv2_web_acl.this[0].rule : {
      for o in one(one(r.statement).managed_rule_group_statement).rule_action_override : o.name => length(one(o.action_to_use).count)
      } if r.name == "CommonRuleSet"]) == {
      SizeRestrictions_BODY = 1
      NoUserAgent_HEADER    = 1
    }
    error_message = "The core rule set only counts large bodies and missing User-Agents; the label rules decide."
  }
  assert {
    condition = ({ for r in aws_wafv2_web_acl.this[0].rule : r.name => length(one(one(r.statement).managed_rule_group_statement).scope_down_statement) if length(one(r.statement).managed_rule_group_statement) > 0 } == {
      AmazonIpReputationList = 0
      KnownBadInputs         = 0
      CommonRuleSet          = 1
      SQLiRuleSet            = 1
    })
    error_message = "Only the core and SQL injection rule groups skip the webhook and the uploads."
  }
  assert {
    condition = (one([for r in aws_wafv2_web_acl.this[0].rule : one(one(r.statement).rate_based_statement).limit if r.name == "RateLimit"]) == 3000 &&
      one([for r in aws_wafv2_web_acl.this[0].rule : one(one(r.statement).rate_based_statement).aggregate_key_type if r.name == "RateLimit"]) == "IP" &&
    one([for r in aws_wafv2_web_acl.this[0].rule : one(one(r.statement).rate_based_statement).evaluation_window_sec if r.name == "RateLimit"]) == 300)
    error_message = "The rate rule allows 3,000 requests per address in five minutes."
  }
  assert {
    condition     = one([for r in aws_wafv2_web_acl.this[0].rule : length(one(one(one(r.statement).rate_based_statement).scope_down_statement).not_statement) if r.name == "RateLimit"]) == 1
    error_message = "The rate rule does not count the environment's own NAT addresses (the web app's server calling the API)."
  }
  assert {
    condition = (one([for r in aws_wafv2_web_acl.this[0].rule : one(one(one(r.statement).and_statement).statement[0].label_match_statement).key if r.name == "OversizeBody"]) == "awswaf:managed:aws:core-rule-set:SizeRestrictions_Body" &&
    one([for r in aws_wafv2_web_acl.this[0].rule : one(one(one(r.statement).and_statement).statement[0].label_match_statement).key if r.name == "NoUserAgent"]) == "awswaf:managed:aws:core-rule-set:NoUserAgent_Header")
    error_message = "The label rules act on the core rule set's labels."
  }
  assert {
    condition     = toset([for x in aws_wafv2_regex_pattern_set.uninspected_body_paths[0].regular_expression : x.regex_string]) == toset(local.waf_uninspected_body_paths)
    error_message = "The pattern set holds the paths the rule groups skip."
  }
  # The legitimate paths. The patterns are matched here with Terraform's
  # regex, whose syntax agrees with WAF's for these patterns.
  assert {
    condition = (alltrue([for p in [
      "/v1/webhooks/meta",
      "/v1/tenants/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/imports",
      "/en/app/contacts/import",
      "/fr/app/contacts/import",
      ] : anytrue([for x in local.waf_uninspected_body_paths : can(regex(x, p))])]) &&
      alltrue([for p in [
        "/v1/webhooks/meta/x",
        "/v1/tenants/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/imports/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/check",
        "/v1/tenants/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/people",
        "/v1/signup",
        "/v1/unsubscribe",
        "/x/v1/webhooks/meta",
    ] : !anytrue([for x in local.waf_uninspected_body_paths : can(regex(x, p))])]))
    error_message = "Only the webhook and the two CSV upload paths skip the body-inspecting rule groups."
  }
  assert {
    condition = (alltrue([for p in [
      "/v1/tenants/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/mailings",
      "/v1/tenants/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/mailings/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f",
      "/v1/tenants/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/imports",
      "/v1/tenants/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/cases/0b5c8f1e-3c2a-4d7e-9f10-2a3b4c5d6e7f/notes",
      "/v1/webhooks/meta",
      "/en/app/email/new",
      "/fr/app/contacts/import",
      ] : anytrue([for x in local.waf_large_body_paths : can(regex(x, p))])]) &&
      alltrue([for p in [
        "/v1/signup",
        "/v1/signup/confirm",
        "/v1/unsubscribe",
        "/v1/invitations/accept",
        "/v1/tenants",
        "/en/forms/abc",
        "/en/application",
    ] : !anytrue([for x in local.waf_large_body_paths : can(regex(x, p))])]))
    error_message = "Bodies over 8 KB are allowed on signed-in paths and the webhook, and nowhere public."
  }
  assert {
    condition = (aws_cloudwatch_log_group.waf[0].name == "aws-waf-logs-writ-staging" &&
    aws_cloudwatch_log_group.waf[0].retention_in_days == 90)
    error_message = "WAF logs go to a log group named aws-waf-logs-*, kept 90 days."
  }
  assert {
    condition = (length(aws_wafv2_web_acl_logging_configuration.this) == 1 &&
      toset([for f in aws_wafv2_web_acl_logging_configuration.this[0].redacted_fields : one(f.single_header).name if length(f.single_header) > 0]) == toset(["authorization", "cookie"]) &&
    length([for f in aws_wafv2_web_acl_logging_configuration.this[0].redacted_fields : f if length(f.query_string) > 0]) == 1)
    error_message = "WAF logs redact the Authorization and Cookie headers and the query string."
  }
  assert {
    condition = (one(aws_wafv2_web_acl_logging_configuration.this[0].logging_filter).default_behavior == "DROP" &&
    toset([for c in one(one(aws_wafv2_web_acl_logging_configuration.this[0].logging_filter).filter).condition : one(c.action_condition).action]) == toset(["BLOCK", "COUNT", "EXCLUDED_AS_COUNT"]))
    error_message = "WAF logs keep only requests a rule blocked or counted."
  }
  assert {
    condition     = one(one(data.aws_iam_policy_document.waf_logs[0].statement).principals).identifiers == toset(["delivery.logs.amazonaws.com"])
    error_message = "Only the log delivery service may write the WAF logs."
  }
}

run "waf_count_mode" {
  command = plan

  variables {
    waf_mode       = "count"
    waf_rate_limit = 1000
  }

  assert {
    condition = (alltrue([for r in aws_wafv2_web_acl.this[0].rule : length(one(r.override_action).count) == 1 && length(one(r.override_action).none) == 0 if length(r.override_action) > 0]) &&
    alltrue([for r in aws_wafv2_web_acl.this[0].rule : length(one(r.action).count) == 1 && length(one(r.action).block) == 0 if length(r.action) > 0]))
    error_message = "In count mode, nothing is blocked: every rule and rule group only counts."
  }
  assert {
    condition     = one([for r in aws_wafv2_web_acl.this[0].rule : one(one(r.statement).rate_based_statement).limit if r.name == "RateLimit"]) == 1000
    error_message = "The rate limit is a variable."
  }
}

run "waf_mode_must_be_known" {
  command = plan

  variables {
    waf_mode = "off"
  }

  expect_failures = [var.waf_mode]
}

run "waf_off" {
  command = plan

  variables {
    waf_enabled = false
  }

  assert {
    condition = (length(aws_wafv2_web_acl.this) == 0 && length(aws_wafv2_web_acl_association.alb) == 0 &&
    length(aws_wafv2_web_acl_logging_configuration.this) == 0 && length(aws_cloudwatch_log_group.waf) == 0)
    error_message = "With the firewall off, there is no web ACL, association or log."
  }
  assert {
    condition     = aws_lb.this.access_logs[0].enabled
    error_message = "Access logs do not depend on the firewall."
  }
}

run "service_alarms" {
  command = plan

  override_resource {
    target          = aws_sns_topic.alarms
    override_during = plan
    values = {
      arn = "arn:aws:sns:ca-central-1:123456789012:writ-staging-alarms"
    }
  }

  assert {
    condition = alltrue([for a in concat(
      values(aws_cloudwatch_metric_alarm.alb_5xx_rate),
      values(aws_cloudwatch_metric_alarm.unhealthy_targets),
      values(aws_cloudwatch_metric_alarm.no_healthy_targets),
      [aws_cloudwatch_metric_alarm.db_cpu, aws_cloudwatch_metric_alarm.db_free_storage, aws_cloudwatch_metric_alarm.db_freeable_memory],
      aws_cloudwatch_metric_alarm.redis_memory,
      ) : a.alarm_actions == toset(["arn:aws:sns:ca-central-1:123456789012:writ-staging-alarms"]) &&
    a.ok_actions == toset(["arn:aws:sns:ca-central-1:123456789012:writ-staging-alarms"])])
    error_message = "Every service alarm, and its recovery, goes to the alarms topic."
  }
  assert {
    condition     = keys(aws_cloudwatch_metric_alarm.alb_5xx_rate) == ["alb", "target"]
    error_message = "There is a 5xx rate alarm for the application and one for the load balancer itself."
  }
  assert {
    condition = alltrue([for a in aws_cloudwatch_metric_alarm.alb_5xx_rate : a.threshold == 5 &&
      a.comparison_operator == "GreaterThanThreshold" &&
    strcontains(one([for q in a.metric_query : q.expression if coalesce(q.return_data, false)]), ">= 20")])
    error_message = "The 5xx alarms fire above 5% of requests, once there are at least 20 in five minutes."
  }
  assert {
    condition = (toset([for q in aws_cloudwatch_metric_alarm.alb_5xx_rate["target"].metric_query : one(q.metric).metric_name if length(q.metric) > 0]) == toset(["HTTPCode_Target_5XX_Count", "RequestCount"]) &&
    toset([for q in aws_cloudwatch_metric_alarm.alb_5xx_rate["alb"].metric_query : one(q.metric).metric_name if length(q.metric) > 0]) == toset(["HTTPCode_ELB_5XX_Count", "RequestCount"]))
    error_message = "The 5xx alarms divide the target's and the load balancer's own 5xx counts by the requests."
  }
  assert {
    condition = (keys(aws_cloudwatch_metric_alarm.unhealthy_targets) == ["api"] &&
      aws_cloudwatch_metric_alarm.unhealthy_targets["api"].metric_name == "UnHealthyHostCount" &&
      aws_cloudwatch_metric_alarm.unhealthy_targets["api"].statistic == "Minimum" &&
    aws_cloudwatch_metric_alarm.unhealthy_targets["api"].threshold == 0)
    error_message = "An unhealthy API target raises an alarm (Minimum above 0, as AWS recommends)."
  }
  assert {
    condition     = keys(aws_cloudwatch_metric_alarm.no_healthy_targets) == ["api"] && aws_cloudwatch_metric_alarm.no_healthy_targets["api"].treat_missing_data == "breaching"
    error_message = "No healthy API target while one should run raises an alarm."
  }
  assert {
    condition = (aws_cloudwatch_metric_alarm.db_cpu.metric_name == "CPUUtilization" && aws_cloudwatch_metric_alarm.db_cpu.threshold == 80 &&
    aws_cloudwatch_metric_alarm.db_cpu.dimensions.DBInstanceIdentifier == "writ-staging")
    error_message = "Database CPU above 80% raises an alarm."
  }
  assert {
    condition = (aws_cloudwatch_metric_alarm.db_free_storage.metric_name == "FreeStorageSpace" &&
      aws_cloudwatch_metric_alarm.db_free_storage.threshold == 2147483648 &&
    aws_cloudwatch_metric_alarm.db_free_storage.comparison_operator == "LessThanThreshold")
    error_message = "Less than 2 GB of free database storage raises an alarm."
  }
  assert {
    condition = (aws_cloudwatch_metric_alarm.db_freeable_memory.metric_name == "FreeableMemory" &&
      aws_cloudwatch_metric_alarm.db_freeable_memory.threshold == 104857600 &&
    aws_cloudwatch_metric_alarm.db_freeable_memory.comparison_operator == "LessThanThreshold")
    error_message = "Less than 100 MB of freeable database memory raises an alarm."
  }
  assert {
    condition = (length(aws_cloudwatch_metric_alarm.redis_memory) == 1 &&
      aws_cloudwatch_metric_alarm.redis_memory[0].namespace == "AWS/ElastiCache" &&
      aws_cloudwatch_metric_alarm.redis_memory[0].metric_name == "DatabaseMemoryUsagePercentage" &&
    aws_cloudwatch_metric_alarm.redis_memory[0].threshold == 80)
    error_message = "Redis using more than 80% of its memory raises an alarm."
  }
}

run "service_alarms_follow_the_services" {
  command = plan

  variables {
    web_enabled                 = true
    api_desired_count           = 0
    redis_enabled               = false
    alarm_5xx_rate_percent      = 2
    alarm_db_free_storage_gb    = 5
    alarm_db_freeable_memory_mb = 256
  }

  assert {
    condition     = keys(aws_cloudwatch_metric_alarm.unhealthy_targets) == ["api", "web"]
    error_message = "With web on, its target group is watched too."
  }
  assert {
    condition     = keys(aws_cloudwatch_metric_alarm.no_healthy_targets) == ["web"]
    error_message = "Before the first image (no API task), the API's empty target group does not raise an alarm."
  }
  assert {
    condition     = length(aws_cloudwatch_metric_alarm.redis_memory) == 0
    error_message = "Without Redis, there is no Redis alarm."
  }
  assert {
    condition = (alltrue([for a in aws_cloudwatch_metric_alarm.alb_5xx_rate : a.threshold == 2]) &&
      aws_cloudwatch_metric_alarm.db_free_storage.threshold == 5368709120 &&
    aws_cloudwatch_metric_alarm.db_freeable_memory.threshold == 268435456)
    error_message = "The thresholds are variables."
  }
}

# --- Cheaper staging (issue #81) ---------------------------------------------

run "cheaper_staging" {
  command = plan

  variables {
    web_enabled           = true
    worker_enabled        = true
    nat_instance          = true
    cpu_architecture      = "ARM64"
    worker_spot           = true
    office_hours          = {}
    db_backup_window      = "17:00-18:00"
    db_maintenance_window = "tue:18:30-tue:19:30"
  }

  override_data {
    target = module.network.data.aws_ami.fck_nat[0]
    values = {
      id = "ami-0123456789abcdef0"
    }
  }

  assert {
    condition     = output.nat.kind == "instance" && length(module.network.nat_public_ips) == 1
    error_message = "A NAT instance with one address replaces the gateway."
  }
  assert {
    condition = alltrue([for m in [module.api, module.web[0], module.worker[0], module.migrate, module.purge, module.bootstrap_roles] :
    m.cpu_architecture == "ARM64"])
    error_message = "Every task, the one-off ones included, runs on Graviton."
  }
  assert {
    condition = (toset(aws_ecs_cluster_capacity_providers.this[0].capacity_providers) == toset(["FARGATE", "FARGATE_SPOT"]) &&
    module.worker[0].spot && !module.api.spot && !module.web[0].spot)
    error_message = "Only the worker runs on Fargate Spot; the cluster offers it."
  }
  assert {
    condition     = module.worker[0].stop_timeout == 90 && module.api.stop_timeout == null
    error_message = "The worker gets 90 seconds to drain after SIGTERM: more than its 60, within Spot's two minutes."
  }
  assert {
    condition = alltrue([for m in [module.api, module.web[0], module.worker[0]] :
      m.schedule.timezone == "America/Toronto" &&
      m.schedule.start == "cron(0 8 ? * MON-FRI *)" && m.schedule.stop == "cron(0 20 ? * MON-FRI *)" &&
    m.schedule.start_tasks == "1" && m.schedule.stop_tasks == "0"])
    error_message = "The API, web and worker run weekdays 08:00 to 20:00, Toronto time."
  }
  assert {
    condition = (aws_scheduler_schedule.database["start"].schedule_expression == "cron(30 7 ? * MON-FRI *)" &&
      aws_scheduler_schedule.database["stop"].schedule_expression == "cron(15 20 ? * MON-FRI *)" &&
      alltrue([for s in aws_scheduler_schedule.database : s.schedule_expression_timezone == "America/Toronto"]) &&
      aws_scheduler_schedule.database["start"].target[0].arn == "arn:aws:scheduler:::aws-sdk:rds:startDBInstance" &&
      aws_scheduler_schedule.database["stop"].target[0].arn == "arn:aws:scheduler:::aws-sdk:rds:stopDBInstance" &&
    jsondecode(aws_scheduler_schedule.database["stop"].target[0].input) == { DbInstanceIdentifier = "writ-staging" })
    error_message = "The database starts at 07:30, before the services, and stops at 20:15, after them."
  }
  assert {
    condition     = alltrue([for s in aws_scheduler_schedule.database : s.group_name == "writ-staging-office-hours"]) && aws_cloudwatch_metric_alarm.purge_not_started.dimensions.ScheduleGroup == "writ-staging"
    error_message = "The database schedules have their own group, so a failed stop does not raise the purge's alarm."
  }
  assert {
    condition = (aws_scheduler_schedule.purge.schedule_expression == "cron(30 8 ? * MON-FRI *)" &&
      aws_scheduler_schedule.purge.schedule_expression_timezone == "America/Toronto" &&
    aws_scheduler_schedule.purge.state == "ENABLED")
    error_message = "The purge runs at 08:30 on weekdays, while the database runs, instead of at night."
  }
  assert {
    condition = ({ for k, r in aws_cloudwatch_alarm_mute_rule.office_hours : k => [one(one(r.rule).schedule).expression, one(one(r.rule).schedule).duration, one(one(r.rule).schedule).timezone] } == {
      weeknights = ["cron(55 19 * * MON-THU)", "PT12H25M", "America/Toronto"]
      weekend    = ["cron(55 19 * * FRI)", "P2DT12H25M", "America/Toronto"]
    })
    error_message = "Alarms are muted from 19:55 to 08:20 on weeknights, and from Friday 19:55 to Monday 08:20."
  }
  assert {
    condition = alltrue([for r in aws_cloudwatch_alarm_mute_rule.office_hours :
      toset(one(r.mute_targets).alarm_names) == toset([
        "writ-staging-alb-5xx-rate", "writ-staging-target-5xx-rate",
        "writ-staging-api-unhealthy-targets", "writ-staging-web-unhealthy-targets",
        "writ-staging-api-no-healthy-targets", "writ-staging-web-no-healthy-targets",
        "writ-staging-worker-not-running", "writ-staging-worker-errors",
        "writ-staging-db-cpu", "writ-staging-db-free-storage", "writ-staging-db-freeable-memory",
    ])])
    error_message = "The muted alarms are those about the services and the database; Redis and the purge are not muted."
  }
  assert {
    condition     = module.database.backup_window == "17:00-18:00" && module.database.maintenance_window == "tue:18:30-tue:19:30"
    error_message = "Backups and maintenance happen while the database runs."
  }
  assert {
    condition     = output.office_hours.db_start == "cron(30 7 ? * MON-FRI *)" && output.office_hours.services == tolist(["writ-staging-api", "writ-staging-web", "writ-staging-worker"])
    error_message = "The output names the schedule and what it switches off."
  }
}

run "office_hours_move_backups" {
  command = plan

  variables {
    office_hours = {}
  }

  expect_failures = [aws_scheduler_schedule.database]
}

run "office_hours_are_whole_hours_in_a_day" {
  command = plan

  variables {
    office_hours = { start_hour = 0, stop_hour = 20 }
  }

  expect_failures = [var.office_hours]
}

run "worker_must_outlast_its_drain" {
  command = plan

  variables {
    worker_stop_timeout_seconds = 30
  }

  expect_failures = [var.worker_stop_timeout_seconds]
}

run "map_tiles_off_by_default" {
  command = plan

  assert {
    condition     = length(aws_s3_bucket.map_tiles) == 0 && !contains(keys(local.api_environment), "MAP_TILES_BUCKET") && output.map_tiles_bucket == ""
    error_message = "Without map_tiles_enabled there is no basemap bucket, and the API is not told of one."
  }
}

run "map_tiles_on" {
  command = plan

  variables {
    map_tiles_enabled = true
    worker_enabled    = true
  }

  assert {
    condition = (aws_s3_bucket.map_tiles[0].bucket == "writ-staging-map-tiles-123456789012" &&
      local.api_environment.MAP_TILES_BUCKET == "writ-staging-map-tiles-123456789012" &&
      local.api_environment.MAP_TILES_KEY == "basemap.pmtiles" &&
    local.api_environment.MAP_TILES_REGION == "ca-central-1")
    error_message = "The API is told the basemap's bucket, key and region."
  }
  assert {
    condition = (aws_s3_bucket_public_access_block.map_tiles[0].restrict_public_buckets &&
    aws_s3_bucket_public_access_block.map_tiles[0].block_public_policy)
    error_message = "The basemap bucket is private: the API serves its tiles."
  }
  assert {
    condition     = !contains(keys(local.worker_environment), "MAP_TILES_BUCKET") && aws_iam_role_policy.map_tiles_access[0].name == "map-tiles"
    error_message = "Only the API reads the basemap."
  }
}

# Decision 0081: the web app at its own host beside the API's.
run "web_on_its_own_host" {
  command = plan

  variables {
    web_enabled        = true
    web_url            = "https://app.staging.example.ca"
    web_oidc_client_id = "123456789012345678"
    route53_zone_id    = "Z0123456789ABCDEFGHIJ"
  }

  assert {
    condition     = local.web_own_host && local.web_host == "app.staging.example.ca"
    error_message = "web_url on another host gives the web app its own host."
  }
  assert {
    condition = (length(aws_lb_listener_rule.web) == 1 && length(aws_lb_listener_rule.api) == 0 &&
    one(one(aws_lb_listener_rule.web[0].condition).host_header).values == toset(["app.staging.example.ca"]))
    error_message = "The web host goes to the web app; the API keeps every other host, with no path rule."
  }
  assert {
    condition = (length(aws_acm_certificate.web) == 1 && aws_acm_certificate.web["app.staging.example.ca"].domain_name == "app.staging.example.ca" &&
    length(aws_lb_listener_certificate.web) == 1 && length(aws_route53_record.web) == 1)
    error_message = "The web host has its own certificate on the listener and a DNS record."
  }
  assert {
    condition = (local.web_environment.APP_URL == "https://app.staging.example.ca" &&
      local.web_environment.API_URL == "https://api.staging.example.ca" &&
      local.web_environment.NEXT_PUBLIC_API_URL == "https://api.staging.example.ca" &&
      local.web_environment.OIDC_CLIENT_ID == "123456789012345678" &&
    local.web_environment.ENVIRONMENT == "staging")
    error_message = "The web app knows its own address, the API's, and its Zitadel client."
  }
  assert {
    condition     = contains(keys(local.web_secrets), "SESSION_SECRET") && !contains(keys(local.web_environment), "SESSION_SECRET")
    error_message = "The cookie keys reach the web app only as a secret."
  }
  assert {
    # The database URL, the erasure key, Redis and the session secret.
    condition     = length(aws_secretsmanager_secret.session_secret) == 1 && length(local.execution_secrets.app) == 4
    error_message = "The web app's tasks may read their cookie keys."
  }
  assert {
    condition     = output.web.url == "https://app.staging.example.ca" && output.web.session_secret_name == "writ/staging/web/session-secret"
    error_message = "The output names the web app's address and the secret to fill."
  }
}

# Decision 0083: the web app at a host whose DNS is elsewhere, its earlier
# address sent there.
run "web_on_an_outside_host_with_a_redirect" {
  command = plan

  variables {
    web_enabled        = true
    web_url            = "https://www.example.ca"
    web_dns_external   = true
    web_redirect_hosts = ["app.staging.example.ca"]
    route53_zone_id    = "Z0123456789ABCDEFGHIJ"
  }

  assert {
    condition     = toset(keys(aws_acm_certificate.web)) == toset(["www.example.ca", "app.staging.example.ca"]) && length(aws_lb_listener_certificate.web) == 2
    error_message = "The web host and the redirected host each have a certificate on the listener."
  }
  assert {
    condition = (toset(keys(aws_route53_record.web)) == toset(["app.staging.example.ca"]) &&
    toset(keys(aws_route53_record.web_certificate_validation)) == toset(["app.staging.example.ca"]))
    error_message = "Terraform makes DNS records only for hosts in Route 53, not for the outside one."
  }
  assert {
    condition     = one(one(aws_lb_listener_rule.web[0].condition).host_header).values == toset(["www.example.ca"])
    error_message = "The outside host goes to the web app."
  }
  assert {
    condition = (one(one(aws_lb_listener_rule.web_redirect[0].action).redirect).host == "www.example.ca" &&
      one(one(aws_lb_listener_rule.web_redirect[0].action).redirect).status_code == "HTTP_301" &&
      one(one(aws_lb_listener_rule.web_redirect[0].action).redirect).path == "/#{path}" &&
    one(one(aws_lb_listener_rule.web_redirect[0].condition).host_header).values == toset(["app.staging.example.ca"]))
    error_message = "The earlier address is sent to the web host for good, path and query kept."
  }
  assert {
    condition     = local.web_environment.APP_URL == "https://www.example.ca" && output.web.dns.traffic.name == "www.example.ca"
    error_message = "The web app knows its outside address, and the output says which record to add."
  }
}

# A redirected host whose DNS is in another zone (the bare domain beside
# staging's zone): a certificate and the redirect, but no records here.
run "web_redirect_host_in_another_zone" {
  command = plan

  variables {
    web_enabled                 = true
    web_url                     = "https://www.example.ca"
    web_dns_external            = true
    web_redirect_hosts          = ["app.staging.example.ca"]
    web_redirect_hosts_external = ["example.ca"]
    route53_zone_id             = "Z0123456789ABCDEFGHIJ"
  }

  assert {
    condition     = toset(keys(aws_acm_certificate.web)) == toset(["www.example.ca", "app.staging.example.ca", "example.ca"]) && length(aws_lb_listener_certificate.web) == 3
    error_message = "The bare domain has its own certificate on the listener."
  }
  assert {
    condition = (toset(keys(aws_route53_record.web)) == toset(["app.staging.example.ca"]) &&
    toset(keys(aws_route53_record.web_certificate_validation)) == toset(["app.staging.example.ca"]))
    error_message = "Terraform makes no records for a host in another zone."
  }
  assert {
    condition     = one(one(aws_lb_listener_rule.web_redirect[0].condition).host_header).values == toset(["app.staging.example.ca", "example.ca"])
    error_message = "Both redirected hosts are sent to the web host."
  }
  assert {
    condition     = output.web.redirect_dns["example.ca"].traffic.name == "example.ca" && output.web.redirect_hosts == tolist(["app.staging.example.ca", "example.ca"])
    error_message = "The output says which records to add in the other zone."
  }
}

run "web_redirect_hosts_external_are_host_names" {
  command = plan

  variables {
    web_enabled                 = true
    web_url                     = "https://www.example.ca"
    web_redirect_hosts_external = ["https://example.ca"]
  }

  expect_failures = [var.web_redirect_hosts_external]
}

run "web_redirect_hosts_are_host_names" {
  command = plan

  variables {
    web_enabled        = true
    web_url            = "https://www.example.ca"
    web_redirect_hosts = ["https://app.staging.example.ca/"]
  }

  expect_failures = [var.web_redirect_hosts]
}

run "own_mailboxes_off" {
  command = plan

  assert {
    condition = (length(aws_secretsmanager_secret.mailbox_secret_key) == 0 &&
      length(aws_vpc_security_group_egress_rule.tasks_mail_submission) == 0 &&
    !contains(keys(local.api_secrets), "MAILBOX_SECRET_KEY"))
    error_message = "Without own_mailboxes_enabled there is no key, and the tasks reach only HTTPS."
  }
}

run "own_mailboxes_on" {
  command = plan

  variables {
    own_mailboxes_enabled = true
    worker_enabled        = true
  }

  assert {
    condition     = aws_secretsmanager_secret.mailbox_secret_key[0].name == "writ/staging/app/mailbox-secret-key"
    error_message = "MAILBOX_SECRET_KEY has its own empty secret for a person to fill."
  }
  assert {
    condition     = contains(keys(local.api_secrets), "MAILBOX_SECRET_KEY") && contains(keys(local.worker_secrets), "MAILBOX_SECRET_KEY")
    error_message = "The API and the worker get the same key: the worker opens what the API sealed."
  }
  assert {
    condition = (jsonencode(sort([for r in aws_vpc_security_group_egress_rule.tasks_mail_submission : tostring(r.from_port)])) == jsonencode(["465", "587"]) &&
    alltrue([for r in aws_vpc_security_group_egress_rule.tasks_mail_submission : r.to_port == r.from_port && r.ip_protocol == "tcp"]))
    error_message = "The tasks reach mail servers on 465 and 587 only, never 25."
  }
}

run "assist_off_by_default" {
  command = plan

  variables {
    worker_enabled = true
  }

  assert {
    condition = (length(aws_iam_role_policy.worker_assist) == 0 &&
      !contains(keys(local.api_environment), "ASSIST_MODEL") &&
    !contains(keys(local.worker_environment), "ASSIST_MODEL"))
    error_message = "Without assist_enabled nothing may call Bedrock and the assistants stay off."
  }
}

run "assist_on" {
  command = plan

  variables {
    assist_enabled        = true
    assist_monthly_tokens = 5000000
    worker_enabled        = true
  }

  assert {
    condition = (local.api_environment["ASSIST_MODEL"] == "bedrock" &&
      local.worker_environment["ASSIST_MODEL"] == "bedrock" &&
    local.worker_environment["ASSIST_MONTHLY_TOKENS"] == "5000000")
    error_message = "The API and the worker both know the model is Bedrock."
  }
  assert {
    condition = (length(aws_iam_role_policy.worker_assist) == 1 &&
      alltrue([for r in flatten([for s in data.aws_iam_policy_document.worker_assist[0].statement : s.resources]) :
    startswith(r, "arn:aws:bedrock:ca-central-1:") || startswith(r, "arn:aws:bedrock:ca-west-1:")]))
    error_message = "The worker may call models in Canada only."
  }
}

run "assist_monthly_tokens_must_be_whole" {
  command = plan

  variables {
    assist_monthly_tokens = 0
  }

  expect_failures = [var.assist_monthly_tokens]
}
