# Writ's own sign-in pages (decision 0069): the API checks passwords,
# codes and passkeys through Zitadel's Session API as a login client, and
# only the web app's server may call it. Off unless own_sign_in_enabled.
#
# Terraform creates only the empty secrets; a person puts their values
# before the first deploy with own_sign_in_enabled
# (docs/runbooks/zitadel.md):
#   - zitadel-token: a token of a Zitadel machine user with the
#     IAM_LOGIN_CLIENT role;
#   - state-key: 32 random bytes in base64 (openssl rand -base64 32);
#   - client-key: the same, also given to the web app;
#   - introspection-client-id and introspection-client-secret: an API
#     application in the Writ project with Basic authentication, through
#     which the API asks Zitadel about each access token. A password
#     reset then ends every other login, and the API checks the second
#     step itself (OIDC_REQUIRE_MFA with "mfa").

locals {
  signin_secret_names = var.own_sign_in_enabled ? toset(["zitadel-token", "state-key", "client-key", "introspection-client-id", "introspection-client-secret"]) : toset([])
  signin_api_secrets = var.own_sign_in_enabled ? {
    SIGNIN_ZITADEL_TOKEN = aws_secretsmanager_secret.signin["zitadel-token"].arn
    SIGNIN_STATE_KEY     = aws_secretsmanager_secret.signin["state-key"].arn
    SIGNIN_CLIENT_KEY    = aws_secretsmanager_secret.signin["client-key"].arn
    # Not SIGNIN_: these are the API's own, for every request.
    OIDC_INTROSPECTION_CLIENT_ID     = aws_secretsmanager_secret.signin["introspection-client-id"].arn
    OIDC_INTROSPECTION_CLIENT_SECRET = aws_secretsmanager_secret.signin["introspection-client-secret"].arn
  } : {}
  # With introspection, Zitadel says how each sign-in was made, so the API
  # refuses one without a second step itself, as well as the web app.
  signin_mfa_environment = var.own_sign_in_enabled ? {
    OIDC_REQUIRE_MFA = "true"
    OIDC_MFA_METHODS = "mfa"
  } : {}
  # The worker emails reset links, which the API seals with the state key.
  # It never gets the Zitadel token, which can finish anyone's sign-in.
  signin_worker_secrets = var.own_sign_in_enabled ? {
    SIGNIN_STATE_KEY = aws_secretsmanager_secret.signin["state-key"].arn
  } : {}
  signin_web_secrets = var.own_sign_in_enabled ? {
    SIGNIN_CLIENT_KEY = aws_secretsmanager_secret.signin["client-key"].arn
  } : {}
  # Passkeys work only on the domain they were made for, so it is set
  # once per environment; without it the API uses web_url's host.
  signin_environment = var.own_sign_in_enabled && var.signin_passkey_domain != null ? {
    SIGNIN_PASSKEY_DOMAIN = var.signin_passkey_domain
  } : {}
}

resource "aws_secretsmanager_secret" "signin" {
  for_each = local.signin_secret_names

  name                    = "${var.project}/${var.environment}/app/signin-${each.key}"
  description             = "${startswith(each.key, "introspection") ? "OIDC" : "SIGNIN"}_${upper(replace(each.key, "-", "_"))} for Writ's own sign-in pages (decision 0069). Set by a person."
  recovery_window_in_days = 30

  lifecycle {
    precondition {
      condition     = var.web_url != null
      error_message = "own_sign_in_enabled needs web_url: sign-ins finish at the web app's callback."
    }
  }
}
