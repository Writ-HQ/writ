# Writ's own error tracking (decision 0079). The API and the worker keep
# their own errors in the database with nothing to set. The web app's
# server sends its errors to the API with a shared key: off unless
# error_reports_enabled.
#
# Terraform creates only the empty secret; a person puts its value (32
# random bytes in base64: openssl rand -base64 32) before the first deploy
# with error_reports_enabled (docs/runbooks/staging.md).

locals {
  error_reports_secrets = var.error_reports_enabled ? {
    ERROR_REPORT_KEY = aws_secretsmanager_secret.error_report_key[0].arn
  } : {}
}

resource "aws_secretsmanager_secret" "error_report_key" {
  count = var.error_reports_enabled ? 1 : 0

  name                    = "${var.project}/${var.environment}/app/error-report-key"
  description             = "ERROR_REPORT_KEY: the web app's server reports its errors to the API with it (decision 0079). Set by a person."
  recovery_window_in_days = 30
}
