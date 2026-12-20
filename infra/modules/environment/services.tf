# The workloads. api always runs; web and worker are switched on by the
# caller. migrate and bootstrap-roles are one-off tasks with no service,
# and the daily purge is in purge.tf.

locals {
  api_image = "${aws_ecr_repository.this["api"].repository_url}:${var.initial_image_tag}"
  api_url   = "https://${var.domain_name}"

  # The web app's origin, which the API allows (CORS) for the public
  # pages and the worker puts in links (decision 0023). Empty when unset.
  web_url_environment = var.web_url == null ? {} : { WEB_URL = var.web_url }

  api_environment = merge({
    PORT      = tostring(local.api_port)
    LOG_LEVEL = var.log_level
    # staging or production. Outside production the API serves its
    # interactive documentation at /docs.
    ENVIRONMENT   = var.environment
    OIDC_ISSUER   = local.oidc_issuer
    OIDC_AUDIENCE = var.oidc_audience
    # The load balancer is the one proxy in front of the API: the client's
    # address is the last one it adds to X-Forwarded-For (rate limiting).
    TRUSTED_PROXY_HOPS = "1"
  }, local.web_url_environment, local.api_mail_environment, local.files_environment, local.api_inbound_environment, local.meta_environment, local.signin_environment, local.signin_mfa_environment, local.map_tiles_environment, local.assist_environment)
  api_secrets = merge({
    DATABASE_URL = aws_secretsmanager_secret.db["app-url"].arn
    ERASURE_KEY  = aws_secretsmanager_secret.erasure_key.arn
  }, local.redis_on ? { REDIS_URL = aws_secretsmanager_secret.redis_url[0].arn } : {}, local.sentry_secrets, local.meta_secrets, local.webhooks_secrets, local.mailboxes_secrets, local.signin_api_secrets, local.error_reports_secrets)

  # Imports check rows against erased people's fingerprints.
  worker_secrets = merge({
    DATABASE_URL = aws_secretsmanager_secret.db["app-url"].arn
    ERASURE_KEY  = aws_secretsmanager_secret.erasure_key.arn
  }, local.sentry_secrets, local.meta_secrets, local.webhooks_secrets, local.mailboxes_secrets, local.signin_worker_secrets)

  worker_environment = merge({
    LOG_LEVEL      = var.log_level
    PUBLIC_API_URL = local.api_url
  }, local.web_url_environment, local.worker_mail_environment, local.files_environment, local.scan_environment, local.worker_inbound_environment, local.sentry_environment, local.meta_environment, local.assist_environment)
  web_image = "${aws_ecr_repository.this["web"].repository_url}:${var.initial_image_tag}"

  # The role script, preceded by fetching the RDS certificate authorities
  # so that psql can verify the database's certificate.
  bootstrap_roles_script = join("\n", [
    "set -eu",
    "wget -qO \"$PGSSLROOTCERT\" https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem",
    var.db_roles_script,
  ])
}

module "api" {
  source = "../ecs-service"

  name               = local.workloads.api
  container_name     = "api"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.api_image
  execution_role_arn = aws_iam_role.execution["app"].arn
  cpu                = var.api_cpu
  memory             = var.api_memory
  log_retention_days = var.log_retention_days

  container_port = local.api_port
  environment    = local.api_environment
  secrets        = local.api_secrets

  cpu_architecture = var.cpu_architecture
  schedule         = local.service_schedule

  desired_count      = var.api_desired_count
  subnet_ids         = module.network.private_subnet_ids
  security_group_ids = [aws_security_group.tasks.id]
  target_group_arn   = aws_lb_target_group.api.arn

  # A service cannot register with a target group that no listener uses.
  depends_on = [aws_lb_listener.https, aws_lb_listener_rule.api]
}

module "web" {
  source = "../ecs-service"
  count  = var.web_enabled ? 1 : 0

  name               = local.workloads.web
  container_name     = "web"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.web_image
  execution_role_arn = aws_iam_role.execution["app"].arn
  cpu                = var.web_cpu
  memory             = var.web_memory
  log_retention_days = var.log_retention_days

  container_port = local.web_port
  # web.tf. The server's Sentry DSN is a secret; the browser's,
  # NEXT_PUBLIC_SENTRY_DSN, is set when the web image is built (decision
  # 0040).
  environment = local.web_environment
  secrets     = local.web_secrets
  # Next.js writes its cache next to the application.
  readonly_root_filesystem = false

  cpu_architecture = var.cpu_architecture
  schedule         = local.service_schedule

  desired_count      = var.web_desired_count
  subnet_ids         = module.network.private_subnet_ids
  security_group_ids = [aws_security_group.tasks.id]
  target_group_arn   = aws_lb_target_group.web[0].arn

  depends_on = [aws_lb_listener.https, aws_lb_listener_rule.web]
}

# Background jobs (River). Same image as the API, different entrypoint,
# no inbound traffic.
module "worker" {
  source = "../ecs-service"
  count  = var.worker_enabled ? 1 : 0

  name               = local.workloads.worker
  container_name     = "worker"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.api_image
  entry_point        = ["/worker"]
  execution_role_arn = aws_iam_role.execution["app"].arn
  cpu                = var.worker_cpu
  memory             = var.worker_memory
  log_retention_days = var.log_retention_days

  environment = local.worker_environment
  secrets     = local.worker_secrets

  # The worker drains for up to 60 seconds after SIGTERM, also when Fargate
  # Spot takes its task back with two minutes' warning; a job it could not
  # finish is retried by River.
  stop_timeout     = var.worker_stop_timeout_seconds
  cpu_architecture = var.cpu_architecture
  schedule         = local.service_schedule
  capacity_provider_strategy = var.worker_spot ? [
    { capacity_provider = "FARGATE_SPOT", weight = 1 },
  ] : []

  desired_count      = var.worker_desired_count
  subnet_ids         = module.network.private_subnet_ids
  security_group_ids = [aws_security_group.tasks.id]

  depends_on = [aws_ecs_cluster_capacity_providers.this]
}

# Applies database migrations as writ_owner. The deploy workflow runs it,
# with the new image, before it updates the services.
module "migrate" {
  source = "../ecs-service"

  name               = local.workloads.migrate
  container_name     = "migrate"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.api_image
  entry_point        = ["/migrate"]
  command            = ["up"]
  execution_role_arn = aws_iam_role.execution["migrate"].arn
  log_retention_days = var.log_retention_days
  cpu_architecture   = var.cpu_architecture

  secrets = {
    DATABASE_URL = aws_secretsmanager_secret.db["owner-url"].arn
  }

  create_service = false
}

# Creates writ_owner and writ_app and sets their passwords, connecting as
# the RDS admin. A person runs it: once when the environment is created
# and again after rotating the passwords. The deploy role cannot run it.
module "bootstrap_roles" {
  source = "../ecs-service"

  name               = "${local.name}-bootstrap-roles"
  container_name     = "bootstrap-roles"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = var.postgres_client_image
  entry_point        = ["sh", "-c"]
  command            = [local.bootstrap_roles_script]
  execution_role_arn = aws_iam_role.execution["bootstrap"].arn
  log_retention_days = var.log_retention_days
  # The postgres image is published for both architectures.
  cpu_architecture = var.cpu_architecture

  # The certificate bundle is written to /tmp.
  readonly_root_filesystem = false

  environment = {
    PGHOST        = module.database.address
    PGPORT        = tostring(module.database.port)
    PGSSLMODE     = "verify-full"
    PGSSLROOTCERT = "/tmp/rds-global-bundle.pem"
    POSTGRES_DB   = module.database.db_name
    POSTGRES_USER = module.database.admin_username
  }
  secrets = {
    PGPASSWORD          = "${module.database.admin_secret_arn}:password::"
    WRIT_OWNER_PASSWORD = "${aws_secretsmanager_secret.db["role-passwords"].arn}:owner::"
    WRIT_APP_PASSWORD   = "${aws_secretsmanager_secret.db["role-passwords"].arn}:app::"
  }

  create_service = false
}
