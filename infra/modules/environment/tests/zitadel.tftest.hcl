# The environment's own Zitadel (decision 0033), in staging's and
# production's shapes. Plans against a mocked AWS provider: no
# credentials, nothing created.

mock_provider "aws" {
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
  oidc_audience       = "writ-api"
  budget_alert_emails = ["alerts@example.ca"]

  zitadel_enabled     = true
  zitadel_base_domain = "example.ca"
}

# Staging as infra/environments/staging sets it: Graviton, office hours,
# the firewall counting, and counting what it sees on the auth host too.
run "staging_shape" {
  command = plan

  variables {
    route53_zone_id        = "Z0123456789ABCDEFGHIJ"
    cpu_architecture       = "ARM64"
    office_hours           = {}
    db_backup_window       = "17:00-18:00"
    db_maintenance_window  = "tue:18:30-tue:19:30"
    waf_mode               = "count"
    zitadel_waf_body_rules = "inspect"
    worker_enabled         = true
  }

  # --- Host, issuer, certificate -------------------------------------------
  assert {
    condition     = local.zitadel_host == "auth.staging.example.ca" && output.zitadel.url == "https://auth.staging.example.ca"
    error_message = "Staging's Zitadel is at auth.staging.<domain>."
  }
  assert {
    condition     = local.api_environment.OIDC_ISSUER == "https://auth.staging.example.ca" && output.oidc_issuer == "https://auth.staging.example.ca"
    error_message = "The API trusts the environment's own Zitadel."
  }
  assert {
    condition = (aws_acm_certificate.zitadel[0].domain_name == "auth.staging.example.ca" &&
      aws_acm_certificate.zitadel[0].validation_method == "DNS" &&
      length(aws_lb_listener_certificate.zitadel) == 1 &&
      length(aws_route53_record.zitadel_certificate_validation) == 1 &&
    aws_route53_record.zitadel[0].name == "auth.staging.example.ca")
    error_message = "The auth host has its own DNS-validated certificate on the HTTPS listener, and points at the load balancer."
  }

  # --- Listener rules and target groups -----------------------------------
  assert {
    condition     = { for k, r in aws_lb_listener_rule.zitadel : k => r.priority } == { login = 1, root = 2, api = 3 }
    error_message = "The login, root and catch-all rules for the auth host come before the API's rule (priority 10)."
  }
  assert {
    condition = alltrue([for r in aws_lb_listener_rule.zitadel :
    anytrue([for c in r.condition : length(c.host_header) > 0 && toset(one(c.host_header).values) == toset(["auth.staging.example.ca"])])])
    error_message = "Every Zitadel rule matches only the auth host."
  }
  assert {
    condition = (toset(flatten([for c in aws_lb_listener_rule.zitadel["login"].condition : [for p in c.path_pattern : tolist(p.values)]])) == toset(["/ui/v2/login", "/ui/v2/login/*"]) &&
      one([for a in aws_lb_listener_rule.zitadel["root"].action : one(a.redirect).path if a.type == "redirect"]) == "/ui/v2/login/" &&
    length(flatten([for c in aws_lb_listener_rule.zitadel["api"].condition : c.path_pattern])) == 0)
    error_message = "The login UI's paths go to it, / redirects to it, and the rest of the host goes to Zitadel."
  }
  assert {
    condition = (aws_lb_target_group.zitadel[0].port == 8080 && aws_lb_target_group.zitadel[0].protocol_version == "HTTP1" &&
      one(aws_lb_target_group.zitadel[0].health_check).path == "/debug/ready" &&
      aws_lb_target_group.zitadel_login[0].port == 3000 && aws_lb_target_group.zitadel_login[0].protocol_version == "HTTP1" &&
    one(aws_lb_target_group.zitadel_login[0].health_check).path == "/ui/v2/login/ready")
    error_message = "Two HTTP/1.1 target groups, checked on Zitadel's and the login UI's readiness endpoints."
  }

  # --- The service ------------------------------------------------------------
  assert {
    condition = (module.zitadel[0].service_name == "writ-staging-zitadel" &&
      jsonencode([for c in module.zitadel[0].containers : c.name]) == jsonencode(["zitadel", "login"]) &&
    module.zitadel[0].cpu_architecture == "ARM64")
    error_message = "One service whose tasks run Zitadel and its login UI, on Graviton like the rest of staging."
  }
  assert {
    condition = (jsonencode(module.zitadel[0].containers[0].command) == jsonencode(["start", "--masterkeyFromEnv"]) &&
      jsonencode(module.zitadel[0].containers[0].healthCheck.command) == jsonencode(["CMD", "/app/zitadel", "ready"]) &&
    jsonencode(module.zitadel[0].containers[1].dependsOn) == jsonencode([{ condition = "HEALTHY", containerName = "zitadel" }]))
    error_message = "Zitadel starts from its masterkey, checks itself, and the login UI waits for it to be ready."
  }
  assert {
    condition = ({ for e in module.zitadel[0].containers[0].environment : e.name => e.value if contains(["ZITADEL_EXTERNALDOMAIN", "ZITADEL_EXTERNALPORT", "ZITADEL_EXTERNALSECURE", "ZITADEL_TLS_ENABLED", "ZITADEL_SERVICEPING_ENABLED"], e.name) } == {
      ZITADEL_EXTERNALDOMAIN      = "auth.staging.example.ca"
      ZITADEL_EXTERNALPORT        = "443"
      ZITADEL_EXTERNALSECURE      = "true"
      ZITADEL_TLS_ENABLED         = "false"
      ZITADEL_SERVICEPING_ENABLED = "false"
    })
    error_message = "Zitadel serves the auth host over the load balancer's TLS, and sends no Service Ping."
  }
  assert {
    condition     = !strcontains(one([for e in module.zitadel[0].containers[0].environment : e.value if e.name == "ZITADEL_INSTRUMENTATION_LOG_STREAMS"]), "request")
    error_message = "Zitadel does not log requests (client addresses)."
  }
  assert {
    condition     = one([for e in module.zitadel[0].containers[0].environment : e.value if e.name == "ZITADEL_SYSTEMDEFAULTS_MULTIFACTORS_OTP_ISSUER"]) == "Writ"
    error_message = "Authenticator apps show Writ beside their codes, not ZITADEL."
  }
  assert {
    condition = (jsonencode([for s in module.zitadel[0].containers[0].secrets : s.name]) == jsonencode(["ZITADEL_DATABASE_POSTGRES_DSN", "ZITADEL_MASTERKEY"]) &&
    jsonencode([for s in module.zitadel[0].containers[1].secrets : s.name]) == jsonencode(["ZITADEL_SERVICE_USER_TOKEN", "ZITADEL_SESSION_COOKIE_SECRET"]))
    error_message = "The masterkey, the database URL, the login token and the cookie secret come from Secrets Manager."
  }
  assert {
    condition = alltrue([for c in module.zitadel[0].containers : alltrue([for e in c.environment :
    !anytrue([for w in ["MASTERKEY", "DSN", "PASSWORD", "TOKEN", "SECRET"] : strcontains(e.name, w)])])])
    error_message = "No credential is a plain environment variable."
  }
  assert {
    condition = ({ for e in module.zitadel[0].containers[1].environment : e.name => e.value } == {
      ZITADEL_API_URL        = "http://localhost:8080"
      NEXT_PUBLIC_BASE_PATH  = "/ui/v2/login"
      CUSTOM_REQUEST_HEADERS = "Host:auth.staging.example.ca,X-Forwarded-Proto:https"
      PORT                   = "3000"
    })
    error_message = "The login UI reaches Zitadel inside its task, as the public host."
  }

  # --- Secrets ----------------------------------------------------------------
  assert {
    condition = (aws_secretsmanager_secret.zitadel_masterkey[0].name == "writ/staging/zitadel/masterkey" &&
    aws_secretsmanager_secret.zitadel_masterkey[0].recovery_window_in_days == 30)
    error_message = "The masterkey is a secret of its own, kept 30 days after deletion."
  }
  assert {
    condition     = toset(keys(aws_secretsmanager_secret_version.zitadel)) == toset(["database-url", "role-password", "first-admin-password", "login-cookie-secret"])
    error_message = "Terraform writes only the generated secrets (write-only): never the masterkey, nor the login token the setup task puts."
  }
  assert {
    condition     = alltrue([for v in aws_secretsmanager_secret_version.zitadel : v.secret_string == null && v.secret_string_wo_version == 1])
    error_message = "The generated secrets are written through write-only arguments, so they are not in the state."
  }
  assert {
    condition     = { for k, v in local.zitadel_execution_secrets : k => length(v) } == { service = 4, setup = 3, bootstrap = 2 }
    error_message = "Each of Zitadel's execution roles reads only its own secrets, and Writ's cannot read Zitadel's."
  }

  # --- Database ---------------------------------------------------------------
  assert {
    condition = (module.zitadel_database[0].identifier == "writ-staging-zitadel" &&
      module.zitadel_database[0].db_name == "zitadel" &&
      module.zitadel_database[0].instance_class == "db.t4g.micro" &&
      module.zitadel_database[0].multi_az == false &&
    module.zitadel_database[0].backup_retention_days == 7)
    error_message = "Staging's Zitadel has its own small single-zone instance, with 7 days of backups."
  }
  assert {
    condition     = jsonencode(module.zitadel_database[0].allowed_from) == jsonencode(["zitadel"]) && jsonencode(module.database.allowed_from) == jsonencode(["tasks"])
    error_message = "Only Zitadel's tasks reach its database, and they do not reach Writ's."
  }
  assert {
    condition = (module.zitadel_database[0].backup_window == "17:00-18:00" &&
    module.zitadel_database[0].maintenance_window == "tue:18:30-tue:19:30")
    error_message = "Zitadel's database is backed up and maintained while it runs."
  }

  # --- One-off tasks ------------------------------------------------------------
  assert {
    condition = (jsonencode(module.zitadel_setup[0].containers[0].command) == jsonencode(["setup", "--masterkeyFromEnv", "--init-projections=true"]) &&
      module.zitadel_setup[0].containers[1].name == "copy-login-token" &&
      jsonencode(module.zitadel_setup[0].containers[1].dependsOn) == jsonencode([{ condition = "COMPLETE", containerName = "zitadel" }]) &&
    module.zitadel_setup[0].service_name == null)
    error_message = "Setup is a one-off task whose second container copies the login token once setup has finished."
  }
  assert {
    condition = ({ for e in module.zitadel_setup[0].containers[0].environment : e.name => e.value if contains([
      "ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_FORCEMFA", "ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_ALLOWREGISTER",
      "ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_PASSWORDLESSTYPE",
      "ZITADEL_DEFAULTINSTANCE_LOCKOUTPOLICY_MAXPASSWORDATTEMPTS", "ZITADEL_DEFAULTINSTANCE_LOCKOUTPOLICY_MAXOTPATTEMPTS",
      "ZITADEL_DEFAULTINSTANCE_OIDCSETTINGS_ACCESSTOKENLIFETIME", "ZITADEL_DEFAULTINSTANCE_RESTRICTIONS_ALLOWEDLANGUAGES",
      "ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORDCHANGEREQUIRED", "ZITADEL_DEFAULTINSTANCE_FEATURES_LOGINV2_REQUIRED",
      ], e.name) } == {
      ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_FORCEMFA              = "true"
      ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_ALLOWREGISTER         = "false"
      ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_PASSWORDLESSTYPE      = "1"
      ZITADEL_DEFAULTINSTANCE_LOCKOUTPOLICY_MAXPASSWORDATTEMPTS = "5"
      ZITADEL_DEFAULTINSTANCE_LOCKOUTPOLICY_MAXOTPATTEMPTS      = "5"
      ZITADEL_DEFAULTINSTANCE_OIDCSETTINGS_ACCESSTOKENLIFETIME  = "1h"
      ZITADEL_DEFAULTINSTANCE_RESTRICTIONS_ALLOWEDLANGUAGES     = "en,fr"
      ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORDCHANGEREQUIRED    = "true"
      ZITADEL_DEFAULTINSTANCE_FEATURES_LOGINV2_REQUIRED         = "true"
    })
    error_message = "The instance starts with a second factor required, passkeys allowed, lockout after five failures, no registration, one-hour access tokens, English and French, and Login V2."
  }
  assert {
    condition     = jsonencode(module.zitadel_init[0].containers[0].command) == jsonencode(["init", "zitadel"]) && jsonencode([for s in module.zitadel_init[0].containers[0].secrets : s.name]) == jsonencode(["ZITADEL_DATABASE_POSTGRES_DSN"])
    error_message = "init creates the schemas as the zitadel role, with no admin credentials."
  }
  assert {
    condition     = jsonencode([for s in module.zitadel_bootstrap_db[0].containers[0].secrets : s.name]) == jsonencode(["PGPASSWORD", "ZITADEL_DB_PASSWORD"])
    error_message = "Only the bootstrap task reads the RDS admin password."
  }

  # --- Staging's hours ------------------------------------------------------------
  assert {
    condition = (module.zitadel[0].schedule.start == "cron(45 7 ? * MON-FRI *)" &&
      module.zitadel[0].schedule.stop == "cron(0 20 ? * MON-FRI *)" &&
    module.zitadel[0].schedule.timezone == "America/Toronto")
    error_message = "Zitadel starts at 07:45, before the API, and stops with the services at 20:00."
  }
  assert {
    condition = (aws_scheduler_schedule.zitadel_database["start"].schedule_expression == "cron(30 7 ? * MON-FRI *)" &&
      aws_scheduler_schedule.zitadel_database["stop"].schedule_expression == "cron(15 20 ? * MON-FRI *)" &&
    jsondecode(aws_scheduler_schedule.zitadel_database["stop"].target[0].input) == { DbInstanceIdentifier = "writ-staging-zitadel" })
    error_message = "Zitadel's database starts and stops with Writ's."
  }
  assert {
    condition     = jsonencode(output.office_hours.services) == jsonencode(["writ-staging-api", "writ-staging-worker", "writ-staging-zitadel"]) && jsonencode(output.office_hours.databases) == jsonencode(["writ-staging", "writ-staging-zitadel"])
    error_message = "The output names Zitadel among what is switched off."
  }
  assert {
    condition = alltrue([for r in aws_cloudwatch_alarm_mute_rule.office_hours : length(setsubtract(toset([
      "writ-staging-zitadel-unhealthy-targets", "writ-staging-zitadel-login-no-healthy-targets",
      "writ-staging-zitadel-not-running", "writ-staging-zitadel-db-cpu", "writ-staging-zitadel-5xx-rate",
    ]), toset(one(r.mute_targets).alarm_names))) == 0])
    error_message = "Zitadel's alarms are muted while staging is off."
  }

  # --- Alarms -------------------------------------------------------------------
  assert {
    condition = (toset(keys(aws_cloudwatch_metric_alarm.zitadel)) == toset(["db-cpu", "db-free-storage", "db-freeable-memory", "db-connections", "errors", "not-running"]) &&
      length(aws_cloudwatch_metric_alarm.zitadel_5xx_rate) == 1 &&
    toset(keys(aws_cloudwatch_metric_alarm.no_healthy_targets)) == toset(["api", "zitadel", "zitadel-login"]))
    error_message = "Zitadel has its database, error, running, 5xx and target alarms."
  }
  assert {
    condition     = aws_cloudwatch_metric_alarm.zitadel["db-cpu"].dimensions.DBInstanceIdentifier == "writ-staging-zitadel"
    error_message = "The database alarms watch Zitadel's own instance."
  }

  # --- Firewall -------------------------------------------------------------------
  assert {
    condition = (one([for r in aws_wafv2_web_acl.this[0].rule : r.priority if r.name == "AuthRateLimit"]) == 1 &&
      one([for r in aws_wafv2_web_acl.this[0].rule : length(one(r.action).count) if r.name == "AuthRateLimit"]) == 1 &&
    one([for r in aws_wafv2_web_acl.this[0].rule : one(one(r.statement).rate_based_statement).limit if r.name == "AuthRateLimit"]) == 300)
    error_message = "Sign-in attempts have their own rate rule, counting in staging."
  }
  assert {
    condition = alltrue([for r in aws_wafv2_web_acl.this[0].rule :
      length(one(one(one(one(r.statement).managed_rule_group_statement).scope_down_statement).not_statement).statement[0].or_statement) == 0
    if contains(["CommonRuleSet", "SQLiRuleSet"], r.name)])
    error_message = "In staging the body rules see the auth host, in count mode, so what they would block can be reviewed."
  }

  # --- Deploys ------------------------------------------------------------------
  assert {
    condition     = toset(keys(output.zitadel.run_task_commands)) == toset(["bootstrap_db", "init", "setup"])
    error_message = "The output gives the one-off tasks' commands."
  }
  assert {
    condition     = output.zitadel.smtp.from == "no-reply@example.ca" && output.zitadel.smtp.from_name == "Writ" && output.zitadel.smtp.host == "email-smtp.ca-central-1.amazonaws.com:587"
    error_message = "Zitadel sends as no-reply@<domain>, shown as Writ, through SES in ca-central-1."
  }
}

# Production: auth.<domain>, two tasks, db.t4g.small in two zones, 30 days
# of backups, always on, x86, and the body rules leave sign-in alone until
# staging's review.
run "production_shape" {
  command = plan

  variables {
    environment                      = "production"
    vpc_cidr                         = "10.30.0.0/16"
    domain_name                      = "api.example.ca"
    create_github_oidc_provider      = false
    single_nat_gateway               = false
    zitadel_desired_count            = 2
    zitadel_db_instance_class        = "db.t4g.small"
    zitadel_db_multi_az              = true
    zitadel_db_backup_retention_days = 30
  }

  assert {
    condition     = local.zitadel_host == "auth.example.ca" && local.api_environment.OIDC_ISSUER == "https://auth.example.ca"
    error_message = "Production's Zitadel is at auth.<domain>, and is the API's issuer."
  }
  assert {
    condition = (module.zitadel_database[0].identifier == "writ-production-zitadel" &&
      module.zitadel_database[0].instance_class == "db.t4g.small" &&
      module.zitadel_database[0].multi_az == true &&
    module.zitadel_database[0].backup_retention_days == 30)
    error_message = "Production's Zitadel database is a db.t4g.small in two zones, with 30 days of backups."
  }
  assert {
    condition     = module.zitadel[0].desired_count == 2 && !module.zitadel[0].scheduled && length(aws_scheduler_schedule.zitadel_database) == 0
    error_message = "Production runs two Zitadel tasks all the time."
  }
  assert {
    condition     = module.zitadel[0].cpu_architecture == "X86_64" && module.zitadel_setup[0].cpu_architecture == "X86_64"
    error_message = "Production's Zitadel tasks are x86 like its others."
  }
  assert {
    condition     = length(aws_route53_record.zitadel) == 0 && length(aws_route53_record.zitadel_certificate_validation) == 0 && !output.zitadel.dns_record_created
    error_message = "Without a hosted zone, the auth host's records are outputs to add by hand."
  }
  assert {
    condition = alltrue([for r in aws_wafv2_web_acl.this[0].rule :
      length(one(one(one(one(r.statement).managed_rule_group_statement).scope_down_statement).not_statement).statement[0].or_statement) == 1
    if contains(["CommonRuleSet", "SQLiRuleSet"], r.name)])
    error_message = "In production the body rules skip the auth host (and the webhook and uploads)."
  }
  assert {
    condition     = one([for r in aws_wafv2_web_acl.this[0].rule : length(one(r.action).block) if r.name == "AuthRateLimit"]) == 1
    error_message = "In production the sign-in rate rule blocks."
  }
}

run "zitadel_needs_a_domain" {
  command = plan

  variables {
    zitadel_base_domain = null
  }

  expect_failures = [var.zitadel_base_domain]
}

# Fargate offers only some CPU and memory pairs; 512 CPU with 1536 MiB
# failed at apply (RegisterTaskDefinition), so the plan refuses it.
run "zitadel_size_fargate_offers" {
  command = plan

  variables {
    zitadel_cpu    = 512
    zitadel_memory = 1536
  }

  expect_failures = [var.zitadel_memory]
}

run "one_issuer_only" {
  command = plan

  variables {
    oidc_issuer = "https://auth.example.ca"
  }

  expect_failures = [var.oidc_issuer]
}

run "first_apply_before_the_images" {
  command = plan

  variables {
    zitadel_desired_count = 0
  }

  assert {
    condition     = module.zitadel[0].desired_count == 0 && !contains(keys(aws_cloudwatch_metric_alarm.zitadel), "not-running")
    error_message = "Before the images and setup, no Zitadel task runs and none is expected."
  }
  assert {
    condition     = !contains(keys(aws_cloudwatch_metric_alarm.no_healthy_targets), "zitadel")
    error_message = "An empty Zitadel target group raises no alarm before the first start."
  }
}

# The upgrade workflow reads infra/zitadel/release.json; Terraform's
# defaults must name the same release.
run "release_file_agrees" {
  command = plan

  assert {
    condition = (var.zitadel_version == jsondecode(file("${path.module}/../../zitadel/release.json")).version &&
      var.zitadel_image_digests.zitadel == jsondecode(file("${path.module}/../../zitadel/release.json")).zitadel &&
    var.zitadel_image_digests.login == jsondecode(file("${path.module}/../../zitadel/release.json")).login)
    error_message = "zitadel_version and zitadel_image_digests must equal infra/zitadel/release.json."
  }
}
