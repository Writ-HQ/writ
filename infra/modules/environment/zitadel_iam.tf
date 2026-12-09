# Zitadel's execution roles, one per kind of task, each reading only its
# own secrets (decision 0033, as decision 0003 does for Writ's tasks):
#
#   service    the masterkey, the database URL, the login UI's token and
#              cookie secret
#   setup      the masterkey, the database URL and the first
#              administrator's password (setup and init)
#   bootstrap  the zitadel role's password and the RDS admin secret
#
# None of Writ's roles can read any of these.

locals {
  zitadel_execution_secrets = local.zitadel_on ? {
    service = [
      aws_secretsmanager_secret.zitadel_masterkey[0].arn,
      aws_secretsmanager_secret.zitadel["database-url"].arn,
      aws_secretsmanager_secret.zitadel["login-client-pat"].arn,
      aws_secretsmanager_secret.zitadel["login-cookie-secret"].arn,
    ]
    setup = [
      aws_secretsmanager_secret.zitadel_masterkey[0].arn,
      aws_secretsmanager_secret.zitadel["database-url"].arn,
      aws_secretsmanager_secret.zitadel["first-admin-password"].arn,
    ]
    bootstrap = [
      aws_secretsmanager_secret.zitadel["role-password"].arn,
      module.zitadel_database[0].admin_secret_arn,
    ]
  } : {}
}

resource "aws_iam_role" "zitadel_execution" {
  for_each = local.zitadel_on ? toset(["service", "setup", "bootstrap"]) : toset([])

  name               = "${local.name}-zitadel-${each.key}-execution"
  assume_role_policy = data.aws_iam_policy_document.assume_ecs_tasks.json
}

resource "aws_iam_role_policy_attachment" "zitadel_execution" {
  for_each = aws_iam_role.zitadel_execution

  role       = each.value.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

data "aws_iam_policy_document" "zitadel_execution_secrets" {
  for_each = local.zitadel_on ? toset(["service", "setup", "bootstrap"]) : toset([])

  statement {
    actions   = ["secretsmanager:GetSecretValue"]
    resources = local.zitadel_execution_secrets[each.key]
  }
}

resource "aws_iam_role_policy" "zitadel_execution_secrets" {
  for_each = aws_iam_role.zitadel_execution

  name   = "read-own-secrets"
  role   = each.value.id
  policy = data.aws_iam_policy_document.zitadel_execution_secrets[each.key].json
}

# The setup task's copier puts the login UI's token in its secret: that
# one secret, write only.
data "aws_iam_policy_document" "zitadel_setup_task" {
  count = local.zitadel_on ? 1 : 0

  statement {
    sid       = "PutLoginClientToken"
    actions   = ["secretsmanager:PutSecretValue"]
    resources = [aws_secretsmanager_secret.zitadel["login-client-pat"].arn]
  }
}

resource "aws_iam_role_policy" "zitadel_setup_task" {
  count = local.zitadel_on ? 1 : 0

  name   = "put-login-client-token"
  role   = module.zitadel_setup[0].task_role_name
  policy = data.aws_iam_policy_document.zitadel_setup_task[0].json
}
