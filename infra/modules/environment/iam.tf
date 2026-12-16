# Execution roles: what ECS itself may do to start a task (pull the image,
# write logs, read the secrets it injects). One per kind of task, so each
# can read only its own secrets.

data "aws_iam_policy_document" "assume_ecs_tasks" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

locals {
  execution_secrets = {
    # The API, the worker and the web app: the database, the erasure
    # key, the API's Redis URL when Redis is on, the error tracker's DSN,
    # Meta's secrets, the webhook key, the sign-in secrets and the error
    # report key when each is on.
    app = concat(
      [aws_secretsmanager_secret.db["app-url"].arn, aws_secretsmanager_secret.erasure_key.arn],
      aws_secretsmanager_secret.redis_url[*].arn,
      aws_secretsmanager_secret.sentry_dsn[*].arn,
      [for s in aws_secretsmanager_secret.meta : s.arn],
      aws_secretsmanager_secret.webhook_secret_key[*].arn,
      aws_secretsmanager_secret.mailbox_secret_key[*].arn,
      [for s in aws_secretsmanager_secret.signin : s.arn],
      aws_secretsmanager_secret.error_report_key[*].arn,
      aws_secretsmanager_secret.session_secret[*].arn,
    )
    migrate = [aws_secretsmanager_secret.db["owner-url"].arn]
    # The purge, as writ_owner like the migration, with a role of its own
    # so that each can be traced and changed apart. `purge erase`, run by
    # a person on the same task, needs the erasure key.
    purge = [aws_secretsmanager_secret.db["owner-url"].arn, aws_secretsmanager_secret.erasure_key.arn]
    bootstrap = [
      aws_secretsmanager_secret.db["role-passwords"].arn,
      module.database.admin_secret_arn,
    ]
  }
}

resource "aws_iam_role" "execution" {
  for_each = local.execution_secrets

  name               = "${local.name}-${each.key}-execution"
  assume_role_policy = data.aws_iam_policy_document.assume_ecs_tasks.json
}

resource "aws_iam_role_policy_attachment" "execution" {
  for_each = aws_iam_role.execution

  role       = each.value.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

data "aws_iam_policy_document" "execution_secrets" {
  for_each = local.execution_secrets

  statement {
    actions   = ["secretsmanager:GetSecretValue"]
    resources = each.value
  }
}

resource "aws_iam_role_policy" "execution_secrets" {
  for_each = aws_iam_role.execution

  name   = "read-own-secrets"
  role   = each.value.id
  policy = data.aws_iam_policy_document.execution_secrets[each.key].json
}
