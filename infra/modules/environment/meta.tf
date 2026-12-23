# Facebook Pages and Instagram through Meta's Graph API (decisions 0024,
# 0029): META_APP_ID and META_GRAPH_VERSION in plain text, and
# META_APP_SECRET, META_VERIFY_TOKEN and SOCIAL_TOKEN_KEY as secrets, for
# the API and the worker (and META_APP_ID for the web app, whose login
# dialog must use the same app). Off unless meta is set.
#
# Terraform creates only the empty secrets; a person puts their values
# before the first deploy with meta set (an ECS task cannot start with a
# secret that has no value, and the API refuses half a Meta setup). See
# docs/runbooks/pilot.md. SOCIAL_TOKEN_KEY seals the Pages' tokens in the
# database: a new value means every account must be connected again.

locals {
  meta_on = var.meta != null

  meta_environment = local.meta_on ? merge(
    { META_APP_ID = var.meta.app_id },
    var.meta.graph_version == null ? {} : { META_GRAPH_VERSION = var.meta.graph_version },
  ) : {}
  meta_secrets = local.meta_on ? {
    META_APP_SECRET   = aws_secretsmanager_secret.meta["app-secret"].arn
    META_VERIFY_TOKEN = aws_secretsmanager_secret.meta["verify-token"].arn
    SOCIAL_TOKEN_KEY  = aws_secretsmanager_secret.meta["social-token-key"].arn
  } : {}
  web_meta_environment = local.meta_on ? {
    META_APP_ID    = var.meta.app_id
    META_INSTAGRAM = tostring(var.meta.instagram)
  } : {}

  meta_secret_descriptions = {
    "app-secret"       = "META_APP_SECRET: the Meta app's secret, from the app's dashboard (decision 0029). Set by a person."
    "verify-token"     = "META_VERIFY_TOKEN: the token Meta sends when its webhook is set up (decision 0024): openssl rand -hex 32. Set by a person."
    "social-token-key" = "SOCIAL_TOKEN_KEY: 32 random bytes in base64 sealing the Pages' tokens (decision 0024). Set by a person; a new value means connecting every account again."
  }
}

resource "aws_secretsmanager_secret" "meta" {
  for_each = local.meta_on ? local.meta_secret_descriptions : {}

  name                    = "${var.project}/${var.environment}/app/meta-${each.key}"
  description             = each.value
  recovery_window_in_days = 30
}
