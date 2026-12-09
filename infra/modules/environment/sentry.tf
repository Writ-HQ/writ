# Error reporting (decision 0040): SENTRY_DSN for the API, the worker and
# the web app. Off unless sentry_enabled; without the DSN nothing is sent.
#
# Terraform creates only the empty secret; a person puts the DSN in it
# before the first deploy with sentry_enabled (an ECS task cannot start
# with a secret that has no value). The host is a decision for a person
# (docs/before-launch.md): Writ keeps all data in ca-central-1 and
# sentry.io has no Canadian region.

locals {
  sentry_on = var.sentry_enabled

  # The secret each service gets, and the environment its reports name.
  # The API names it from ENVIRONMENT itself.
  sentry_secrets     = local.sentry_on ? { SENTRY_DSN = aws_secretsmanager_secret.sentry_dsn[0].arn } : {}
  sentry_environment = local.sentry_on ? { SENTRY_ENVIRONMENT = var.environment } : {}
}

resource "aws_secretsmanager_secret" "sentry_dsn" {
  count = local.sentry_on ? 1 : 0

  name                    = "${var.project}/${var.environment}/app/sentry-dsn"
  description             = "SENTRY_DSN: the error tracker's DSN (decision 0040). Set by a person."
  recovery_window_in_days = 7
}
