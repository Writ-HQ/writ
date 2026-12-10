# Outgoing webhooks (decision 0059): WEBHOOK_SECRET_KEY seals each
# endpoint's signing secret, for the API (which makes them) and the worker
# (which signs deliveries). Off unless webhooks_enabled; without it,
# endpoints cannot be added.
#
# Terraform creates only the empty secret; a person puts the value
# (openssl rand -base64 32) before the first deploy with webhooks_enabled.
# A new value means every endpoint's secret must be made again.

locals {
  webhooks_secrets = var.webhooks_enabled ? { WEBHOOK_SECRET_KEY = aws_secretsmanager_secret.webhook_secret_key[0].arn } : {}
}

resource "aws_secretsmanager_secret" "webhook_secret_key" {
  count = var.webhooks_enabled ? 1 : 0

  name                    = "${var.project}/${var.environment}/app/webhook-secret-key"
  description             = "WEBHOOK_SECRET_KEY: 32 random bytes in base64 sealing webhook endpoints' secrets (decision 0059). Set by a person."
  recovery_window_in_days = 30
}
