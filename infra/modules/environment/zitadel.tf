# The environment's own Zitadel, the identity provider (decision 0033):
# sign-in data stays in ca-central-1 with everything else.
#
# One Fargate service; each task runs two containers, the Zitadel API and
# the Login V2 UI, which reaches the API at localhost over HTTP/2
# cleartext (an ALB target group cannot carry that between tasks). Its own
# host name on the shared load balancer (zitadel_alb.tf), its own RDS
# instance that Writ's tasks cannot reach, and its own secrets.
#
# Zitadel runs in phases, each its own task definition:
#   zitadel-bootstrap-db  once, by a person: the zitadel role and database
#   zitadel-init          once, by a person: `zitadel init zitadel`
#   zitadel-setup         the first time and before every version change,
#                         by the upgrade workflow (.github/workflows/
#                         zitadel.yml): migrates and, the first time,
#                         creates the instance and the login UI's token
#   zitadel               the service: `zitadel start`
# docs/runbooks/zitadel.md has the order and the commands.
#
# Unlike the API, the images are Terraform's: zitadel_version names the
# tag in ECR, which the upgrade workflow builds from the pinned digests.

locals {
  zitadel_on = var.zitadel_enabled

  # auth.<domain> in production, auth.<environment>.<domain> elsewhere.
  zitadel_host = local.zitadel_on ? (
    var.environment == "production" ? "auth.${var.zitadel_base_domain}" : "auth.${var.environment}.${var.zitadel_base_domain}"
  ) : null
  zitadel_url = local.zitadel_on ? "https://${local.zitadel_host}" : null

  # The issuer the API trusts: the environment's own Zitadel, or the one
  # given (variables.tf checks that exactly one is set).
  oidc_issuer = local.zitadel_on ? local.zitadel_url : var.oidc_issuer

  zitadel_port       = 8080
  zitadel_login_port = 3000
  zitadel_login_path = "/ui/v2/login"

  zitadel_workloads = {
    service      = "${local.name}-zitadel"
    setup        = "${local.name}-zitadel-setup"
    init         = "${local.name}-zitadel-init"
    bootstrap_db = "${local.name}-zitadel-bootstrap-db"
  }

  zitadel_mail_from = local.zitadel_on ? coalesce(var.zitadel_mail_from, "no-reply@${var.zitadel_base_domain}") : null

  # Where the login UI's token goes, on a volume only the setup task has.
  zitadel_bootstrap_dir = "/zitadel/bootstrap"
  zitadel_pat_file      = "${local.zitadel_bootstrap_dir}/login-client.pat"
}

# --- Images ------------------------------------------------------------------

# Writ's copies, so tasks never pull from ghcr.io at start-up. zitadel is
# upstream plus the RDS certificate authorities (infra/zitadel/Dockerfile);
# zitadel-login is upstream unchanged. Tags are immutable.
resource "aws_ecr_repository" "zitadel" {
  for_each = local.zitadel_on ? toset(["zitadel", "zitadel-login"]) : toset([])

  name                 = "${local.name}-${each.key}"
  image_tag_mutability = "IMMUTABLE"

  image_scanning_configuration {
    scan_on_push = true
  }

  encryption_configuration {
    encryption_type = "AES256"
  }
}

resource "aws_ecr_lifecycle_policy" "zitadel" {
  for_each = aws_ecr_repository.zitadel

  repository = each.value.name
  policy = jsonencode({
    rules = [{
      rulePriority = 1
      description  = "Keep the last releases, enough to go back to the one before"
      selection = {
        tagStatus   = "any"
        countType   = "imageCountMoreThan"
        countNumber = 10
      }
      action = { type = "expire" }
    }]
  })
}

locals {
  zitadel_image       = local.zitadel_on ? "${aws_ecr_repository.zitadel["zitadel"].repository_url}:${var.zitadel_version}" : null
  zitadel_login_image = local.zitadel_on ? "${aws_ecr_repository.zitadel["zitadel-login"].repository_url}:${var.zitadel_version}" : null
}

# --- Network -----------------------------------------------------------------

# Zitadel's tasks: in from the load balancer on the API's and the login
# UI's ports; out to their own database, to SES's SMTP port, and HTTPS
# (ECR, Secrets Manager, CloudWatch Logs) through the NAT. Writ's tasks
# are in another group, which Zitadel's database does not admit.
resource "aws_security_group" "zitadel_tasks" {
  count = local.zitadel_on ? 1 : 0

  name        = "${local.name}-zitadel-tasks"
  description = "Zitadel tasks"
  vpc_id      = module.network.vpc_id

  tags = { Name = "${local.name}-zitadel-tasks" }
}

resource "aws_vpc_security_group_ingress_rule" "zitadel_from_alb" {
  for_each = local.zitadel_on ? { zitadel = local.zitadel_port, login = local.zitadel_login_port } : {}

  security_group_id            = aws_security_group.zitadel_tasks[0].id
  description                  = "Zitadel ${each.key} from the load balancer"
  referenced_security_group_id = aws_security_group.alb.id
  ip_protocol                  = "tcp"
  from_port                    = each.value
  to_port                      = each.value
}

resource "aws_vpc_security_group_egress_rule" "zitadel_tasks" {
  for_each = local.zitadel_on ? {
    https = { port = 443, description = "HTTPS to AWS services, through the NAT" }
    smtp  = { port = 587, description = "SMTP (STARTTLS) to Amazon SES in ca-central-1, through the NAT" }
  } : {}

  security_group_id = aws_security_group.zitadel_tasks[0].id
  description       = each.value.description
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = each.value.port
  to_port           = each.value.port
}

resource "aws_vpc_security_group_egress_rule" "zitadel_tasks_postgres" {
  count = local.zitadel_on ? 1 : 0

  security_group_id            = aws_security_group.zitadel_tasks[0].id
  description                  = "PostgreSQL to the Zitadel database"
  referenced_security_group_id = module.zitadel_database[0].security_group_id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_egress_rule" "alb_to_zitadel" {
  for_each = local.zitadel_on ? { zitadel = local.zitadel_port, login = local.zitadel_login_port } : {}

  security_group_id            = aws_security_group.alb.id
  description                  = "To the Zitadel ${each.key} container"
  referenced_security_group_id = aws_security_group.zitadel_tasks[0].id
  ip_protocol                  = "tcp"
  from_port                    = each.value
  to_port                      = each.value
}

# --- Database ----------------------------------------------------------------

# Its own instance (decision 0033): sign-in fails apart from Writ's
# database, restores apart, and has its own admin secret. Only Zitadel's
# tasks, the bootstrap task included, may connect.
module "zitadel_database" {
  source = "../database"
  count  = local.zitadel_on ? 1 : 0

  name       = "${local.name}-zitadel"
  vpc_id     = module.network.vpc_id
  subnet_ids = module.network.private_subnet_ids

  allowed_security_group_ids = { zitadel = aws_security_group.zitadel_tasks[0].id }

  db_name        = "zitadel"
  admin_username = "zitadel_admin"

  engine_version        = var.db_engine_version
  instance_class        = var.zitadel_db_instance_class
  allocated_storage_gb  = var.zitadel_db_allocated_storage_gb
  multi_az              = var.zitadel_db_multi_az
  backup_retention_days = var.zitadel_db_backup_retention_days
  # The same windows as Writ's database: with office_hours, inside working
  # hours (a stopped instance is neither backed up nor maintained).
  backup_window       = var.db_backup_window
  maintenance_window  = var.db_maintenance_window
  deletion_protection = var.deletion_protection
}

# --- Secrets -------------------------------------------------------------------
#
# All under <project>/<environment>/zitadel/, each readable only by the
# execution role that needs it (zitadel_iam.tf). Generated values are
# ephemeral and written through write-only arguments: in no plan or state
# file. The masterkey and the login UI's token are not generated here.

ephemeral "random_password" "zitadel_role" {
  count = local.zitadel_on ? 1 : 0

  length  = 40
  special = false
}

# Zitadel's default password policy wants upper and lower case, a digit
# and a symbol. The administrator changes it at first sign-in.
ephemeral "random_password" "zitadel_first_admin" {
  count = local.zitadel_on ? 1 : 0

  length           = 32
  min_upper        = 2
  min_lower        = 2
  min_numeric      = 2
  min_special      = 2
  override_special = "!#%+-=?_"
}

# Signs the login UI's session cookie; at least 32 characters.
ephemeral "random_password" "zitadel_login_cookie" {
  count = local.zitadel_on ? 1 : 0

  length  = 48
  special = false
}

locals {
  zitadel_generated_secrets = local.zitadel_on ? {
    # verify-full against the RDS authorities in Writ's Zitadel image.
    database-url         = "postgresql://zitadel:${ephemeral.random_password.zitadel_role[0].result}@${module.zitadel_database[0].address}:${module.zitadel_database[0].port}/${module.zitadel_database[0].db_name}?sslmode=verify-full&sslrootcert=/etc/ssl/rds/global-bundle.pem"
    role-password        = ephemeral.random_password.zitadel_role[0].result
    first-admin-password = ephemeral.random_password.zitadel_first_admin[0].result
    login-cookie-secret  = ephemeral.random_password.zitadel_login_cookie[0].result
  } : {}
}

resource "aws_secretsmanager_secret" "zitadel" {
  for_each = local.zitadel_on ? toset(["database-url", "role-password", "first-admin-password", "login-cookie-secret", "login-client-pat"]) : toset([])

  name                    = "${var.project}/${var.environment}/zitadel/${each.key}"
  recovery_window_in_days = 7
}

resource "aws_secretsmanager_secret_version" "zitadel" {
  for_each = local.zitadel_on ? toset(["database-url", "role-password", "first-admin-password", "login-cookie-secret"]) : toset([])

  secret_id                = aws_secretsmanager_secret.zitadel[each.key].id
  secret_string_wo         = local.zitadel_generated_secrets[each.key]
  secret_string_wo_version = var.zitadel_credentials_version
}

# The masterkey encrypts Zitadel's other keys: lost, the instance is lost
# (every user registers again). Terraform creates only the empty secret; a
# person puts exactly 32 characters in once and keeps a copy offline,
# apart from the database's backups, like ERASURE_KEY (secrets.tf). It is
# never generated here, so it is in no plan or state file. It cannot be
# changed once setup has run.
resource "aws_secretsmanager_secret" "zitadel_masterkey" {
  count = local.zitadel_on ? 1 : 0

  name                    = "${var.project}/${var.environment}/zitadel/masterkey"
  description             = "Zitadel's masterkey: exactly 32 characters. Set by a person before the first setup; never change it (docs/runbooks/zitadel.md)."
  recovery_window_in_days = 30

  lifecycle {
    prevent_destroy = true
  }
}

# --- Tasks ---------------------------------------------------------------------

locals {
  # Settings every Zitadel container shares. Some (the external domain)
  # take effect only when setup runs, so setup and start must agree.
  zitadel_environment = local.zitadel_on ? {
    ZITADEL_PORT           = tostring(local.zitadel_port)
    ZITADEL_EXTERNALDOMAIN = local.zitadel_host
    ZITADEL_EXTERNALPORT   = "443"
    ZITADEL_EXTERNALSECURE = "true"
    # The load balancer terminates TLS ("external" mode).
    ZITADEL_TLS_ENABLED = "false"

    # Service Ping is on by default and reports the instance's domains,
    # version and counts to Zitadel's servers. Not from a Canada-only
    # system.
    ZITADEL_SERVICEPING_ENABLED = "false"

    # JSON on stderr, to CloudWatch Logs. Not the request stream (client
    # addresses; the load balancer's access logs have them) and no access
    # log. Tracing and metrics stay off (Zitadel's defaults).
    ZITADEL_INSTRUMENTATION_LOG_STDERR     = "json"
    ZITADEL_INSTRUMENTATION_LOG_STREAMS    = "runtime,ready,event_handler,queue"
    ZITADEL_LOGSTORE_ACCESS_STDOUT_ENABLED = "false"

    # Login V2, served by the login container under /ui/v2/login.
    ZITADEL_DEFAULTINSTANCE_FEATURES_LOGINV2_REQUIRED = "true"
    ZITADEL_DEFAULTINSTANCE_FEATURES_LOGINV2_BASEURI  = "${local.zitadel_url}${local.zitadel_login_path}/"
    ZITADEL_OIDC_DEFAULTLOGINURLV2                    = "${local.zitadel_url}${local.zitadel_login_path}/login?authRequest="
    ZITADEL_OIDC_DEFAULTLOGOUTURLV2                   = "${local.zitadel_url}${local.zitadel_login_path}/logout?post_logout_redirect="
    ZITADEL_SAML_DEFAULTLOGINURLV2                    = "${local.zitadel_url}${local.zitadel_login_path}/login?samlRequest="

    # The name an authenticator app shows beside its codes (Zitadel's
    # default is ZITADEL). Decision 0069, phase 2.
    ZITADEL_SYSTEMDEFAULTS_MULTIFACTORS_OTP_ISSUER = "Writ"
  } : {}

  # What the first setup creates (FirstInstance and DefaultInstance). Read
  # only when the instance is created; later setups ignore them.
  zitadel_setup_environment = local.zitadel_on ? merge(local.zitadel_environment, {
    ZITADEL_FIRSTINSTANCE_INSTANCENAME    = "Writ ${var.environment}"
    ZITADEL_FIRSTINSTANCE_DEFAULTLANGUAGE = "en"
    ZITADEL_FIRSTINSTANCE_ORG_NAME        = "Writ"

    # The first administrator, whose password is in Secrets Manager and
    # must be changed at first sign-in.
    ZITADEL_FIRSTINSTANCE_ORG_HUMAN_USERNAME               = "zitadel-admin"
    ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORDCHANGEREQUIRED = "true"

    # The login UI's own machine user and token, written to the task's
    # volume for the copier to put in Secrets Manager.
    ZITADEL_FIRSTINSTANCE_LOGINCLIENTPATPATH                 = local.zitadel_pat_file
    ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_MACHINE_USERNAME   = "login-client"
    ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_MACHINE_NAME       = "Login V2"
    ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_PAT_EXPIRATIONDATE = var.zitadel_login_client_pat_expiration

    # Decision 0033: second factor required, no self-registration, access
    # tokens for an hour (Zitadel's default is 12), English and French.
    # Refresh tokens keep Zitadel's defaults (30 days idle, 90 in all),
    # longer than the web app's 12-hour session. Passkeys allowed (1;
    # Zitadel's default, stated so it cannot change under us): one alone
    # satisfies Force MFA (decision 0004, checked 2026-12-11).
    ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_FORCEMFA         = "true"
    ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_PASSWORDLESSTYPE = "1"
    # Decision 0069: five wrong passwords or codes lock an account (Zitadel's
    # default, 0, never does); the Session API counts them too.
    ZITADEL_DEFAULTINSTANCE_LOCKOUTPOLICY_MAXPASSWORDATTEMPTS          = "5"
    ZITADEL_DEFAULTINSTANCE_LOCKOUTPOLICY_MAXOTPATTEMPTS               = "5"
    ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_ALLOWREGISTER                  = "false"
    ZITADEL_DEFAULTINSTANCE_RESTRICTIONS_DISALLOWPUBLICORGREGISTRATION = "true"
    ZITADEL_DEFAULTINSTANCE_OIDCSETTINGS_ACCESSTOKENLIFETIME           = "1h"
    ZITADEL_DEFAULTINSTANCE_DEFAULTLANGUAGE                            = "en"
    ZITADEL_DEFAULTINSTANCE_RESTRICTIONS_ALLOWEDLANGUAGES              = "en,fr"
  }) : {}

  zitadel_secrets = local.zitadel_on ? {
    ZITADEL_MASTERKEY             = aws_secretsmanager_secret.zitadel_masterkey[0].arn
    ZITADEL_DATABASE_POSTGRES_DSN = aws_secretsmanager_secret.zitadel["database-url"].arn
  } : {}

  zitadel_login_environment = local.zitadel_on ? {
    # The API in the same task, over HTTP/2 cleartext, addressed as the
    # instance's public host.
    ZITADEL_API_URL        = "http://localhost:${local.zitadel_port}"
    NEXT_PUBLIC_BASE_PATH  = local.zitadel_login_path
    CUSTOM_REQUEST_HEADERS = "Host:${local.zitadel_host},X-Forwarded-Proto:https"
    PORT                   = tostring(local.zitadel_login_port)
  } : {}

  zitadel_login_secrets = local.zitadel_on ? {
    ZITADEL_SERVICE_USER_TOKEN = aws_secretsmanager_secret.zitadel["login-client-pat"].arn
    # Set, so that rotating the token does not sign everyone out of the
    # login UI (without it the cookie key derives from the token).
    ZITADEL_SESSION_COOKIE_SECRET = aws_secretsmanager_secret.zitadel["login-cookie-secret"].arn
  } : {}

  zitadel_bootstrap_script = local.zitadel_on ? join("\n", [
    "set -eu",
    "wget -qO \"$PGSSLROOTCERT\" https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem",
    file("${path.module}/../../zitadel/initdb/01-zitadel-role.sh"),
  ]) : null

  # Puts the token the first setup wrote into its secret. A later setup
  # (an upgrade) writes none, and the secret is left alone.
  zitadel_copy_pat_script = join("\n", [
    "set -eu",
    "if [ -s '${local.zitadel_pat_file}' ]; then",
    "  aws secretsmanager put-secret-value --secret-id \"$PAT_SECRET_ARN\" --secret-string 'file://${local.zitadel_pat_file}' >/dev/null",
    "  echo 'Put the login client token in its secret.'",
    "else",
    "  echo 'No new login client token: the instance already existed. The secret is unchanged.'",
    "fi",
  ])
}

# The service: `zitadel start`, and the login UI beside it.
module "zitadel" {
  source = "../ecs-service"
  count  = local.zitadel_on ? 1 : 0

  name               = local.zitadel_workloads.service
  container_name     = "zitadel"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.zitadel_image
  command            = ["start", "--masterkeyFromEnv"]
  execution_role_arn = aws_iam_role.zitadel_execution["service"].arn
  cpu                = var.zitadel_cpu
  memory             = var.zitadel_memory
  log_retention_days = var.log_retention_days
  cpu_architecture   = var.cpu_architecture

  container_port = local.zitadel_port
  environment    = local.zitadel_environment
  secrets        = local.zitadel_secrets
  # The image has no shell; its own binary checks readiness.
  health_check = { command = ["CMD", "/app/zitadel", "ready"] }

  sidecars = [{
    name  = "login"
    image = local.zitadel_login_image
    port  = local.zitadel_login_port
    # Next.js writes its cache next to the application.
    readonly_root_filesystem = false
    environment              = local.zitadel_login_environment
    secrets                  = local.zitadel_login_secrets
    depends_on               = [{ container_name = "zitadel", condition = "HEALTHY" }]
  }]

  target_group_arn = aws_lb_target_group.zitadel[0].arn
  additional_target_groups = [{
    target_group_arn = aws_lb_target_group.zitadel_login[0].arn
    container_name   = "login"
    container_port   = local.zitadel_login_port
  }]
  # The login container waits for the API's health check before it starts.
  health_check_grace_period_seconds = 180

  schedule = local.zitadel_schedule

  desired_count      = var.zitadel_desired_count
  subnet_ids         = module.network.private_subnet_ids
  security_group_ids = [aws_security_group.zitadel_tasks[0].id]

  depends_on = [aws_lb_listener_rule.zitadel]
}

# `zitadel setup`: migrates the database to the image's version and, the
# first time, creates the instance. The upgrade workflow runs it before
# every version change. A second container copies the login UI's token,
# if this run made one, into Secrets Manager.
module "zitadel_setup" {
  source = "../ecs-service"
  count  = local.zitadel_on ? 1 : 0

  name               = local.zitadel_workloads.setup
  container_name     = "zitadel"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.zitadel_image
  command            = ["setup", "--masterkeyFromEnv", "--init-projections=true"]
  execution_role_arn = aws_iam_role.zitadel_execution["setup"].arn
  cpu                = var.zitadel_cpu
  memory             = var.zitadel_memory
  log_retention_days = var.log_retention_days
  cpu_architecture   = var.cpu_architecture

  environment = local.zitadel_setup_environment
  secrets = merge(local.zitadel_secrets, {
    ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORD = aws_secretsmanager_secret.zitadel["first-admin-password"].arn
  })

  # The task-local volume belongs to root; Zitadel's own user cannot write
  # the token there. Root in this one-off task only, as Zitadel's compose
  # files do.
  essential    = false
  user         = "0"
  volumes      = ["bootstrap"]
  mount_points = [{ source_volume = "bootstrap", container_path = local.zitadel_bootstrap_dir }]

  sidecars = [{
    name        = "copy-login-token"
    image       = var.aws_cli_image
    entry_point = ["sh", "-c"]
    command     = [local.zitadel_copy_pat_script]
    environment = {
      AWS_REGION     = local.region
      PAT_SECRET_ARN = aws_secretsmanager_secret.zitadel["login-client-pat"].arn
    }
    mount_points = [{ source_volume = "bootstrap", container_path = local.zitadel_bootstrap_dir, read_only = true }]
    # COMPLETE, not SUCCESS: the task must end either way, and the
    # workflow reads the setup container's exit code.
    depends_on = [{ container_name = "zitadel", condition = "COMPLETE" }]
  }]

  create_service = false
}

# `zitadel init zitadel`: creates Zitadel's schemas, as the zitadel role.
# Once, by a person, after the bootstrap task. No admin credentials.
module "zitadel_init" {
  source = "../ecs-service"
  count  = local.zitadel_on ? 1 : 0

  name               = local.zitadel_workloads.init
  container_name     = "zitadel"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.zitadel_image
  command            = ["init", "zitadel"]
  execution_role_arn = aws_iam_role.zitadel_execution["setup"].arn
  log_retention_days = var.log_retention_days
  cpu_architecture   = var.cpu_architecture

  secrets = {
    ZITADEL_DATABASE_POSTGRES_DSN = aws_secretsmanager_secret.zitadel["database-url"].arn
  }

  create_service = false
}

# Creates the zitadel role, sets its password and gives it the zitadel
# database, as the RDS admin (Zitadel's "manual provisioning": the RDS
# admin is not a superuser). A person runs it once, and again after
# raising zitadel_credentials_version. The deploy role cannot run it.
module "zitadel_bootstrap_db" {
  source = "../ecs-service"
  count  = local.zitadel_on ? 1 : 0

  name               = local.zitadel_workloads.bootstrap_db
  container_name     = "bootstrap-db"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = var.postgres_client_image
  entry_point        = ["sh", "-c"]
  command            = [local.zitadel_bootstrap_script]
  execution_role_arn = aws_iam_role.zitadel_execution["bootstrap"].arn
  log_retention_days = var.log_retention_days
  cpu_architecture   = var.cpu_architecture

  # The certificate bundle is written to /tmp.
  readonly_root_filesystem = false

  environment = {
    PGHOST        = module.zitadel_database[0].address
    PGPORT        = tostring(module.zitadel_database[0].port)
    PGSSLMODE     = "verify-full"
    PGSSLROOTCERT = "/tmp/rds-global-bundle.pem"
    POSTGRES_DB   = module.zitadel_database[0].db_name
    POSTGRES_USER = module.zitadel_database[0].admin_username
  }
  secrets = {
    PGPASSWORD          = "${module.zitadel_database[0].admin_secret_arn}:password::"
    ZITADEL_DB_PASSWORD = aws_secretsmanager_secret.zitadel["role-password"].arn
  }

  create_service = false
}
