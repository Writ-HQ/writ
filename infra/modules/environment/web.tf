# The web app on the environment's load balancer (decision 0081). With
# web_url on another host than the API's (app.staging.<domain> beside
# api.staging.<domain>), that host gets its own certificate on the HTTPS
# listener (SNI), a DNS record, and a rule ahead of the API's that sends
# it to the web service; every other host stays the API's. With web_url
# unset or on the API's own host, the older layout stays: the web app is
# the default and /v1/* goes to the API (alb.tf).

locals {
  # web_url's host, without a port.
  web_host     = var.web_enabled && var.web_url != null ? split(":", trimprefix(var.web_url, "https://"))[0] : null
  web_own_host = local.web_host != null && local.web_host != var.domain_name

  # What the web app's server reads (web/.env.example). NEXT_PUBLIC_API_URL
  # is written into the build; the deploy reads it from here, so the
  # image and Terraform agree.
  web_environment = merge({
    PORT                = tostring(local.web_port)
    ENVIRONMENT         = var.environment
    APP_URL             = coalesce(var.web_url, local.api_url)
    API_URL             = local.api_url
    NEXT_PUBLIC_API_URL = local.api_url
    OIDC_ISSUER         = local.oidc_issuer
    }, var.web_oidc_client_id == null ? {} : { OIDC_CLIENT_ID = var.web_oidc_client_id },
  local.sentry_environment, local.web_meta_environment)
  web_secrets = merge(
    var.web_enabled ? { SESSION_SECRET = aws_secretsmanager_secret.session_secret[0].arn } : {},
  local.sentry_secrets, local.signin_web_secrets, local.error_reports_secrets)
}

# The keys that seal the sign-in cookie: 32 random bytes in base64. Set by
# a person before the first deploy and never in Terraform, so no copy is
# in a plan or the state:
#   aws secretsmanager put-secret-value --secret-id <name> \
#     --secret-string "$(openssl rand -base64 32)"
# A new key goes first, the old one after it (comma-separated), until
# every session has been refreshed.
resource "aws_secretsmanager_secret" "session_secret" {
  count = var.web_enabled ? 1 : 0

  name                    = "${var.project}/${var.environment}/web/session-secret"
  description             = "SESSION_SECRET: the web app's cookie keys, 32 random bytes in base64 each, comma-separated. Set by a person."
  recovery_window_in_days = 7
}

resource "aws_acm_certificate" "web" {
  count = local.web_own_host ? 1 : 0

  domain_name       = local.web_host
  validation_method = "DNS"

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_route53_record" "web_certificate_validation" {
  for_each = local.web_own_host && var.route53_zone_id != null ? {
    (local.web_host) = one(aws_acm_certificate.web[0].domain_validation_options)
  } : {}

  zone_id         = var.route53_zone_id
  name            = each.value.resource_record_name
  type            = each.value.resource_record_type
  records         = [each.value.resource_record_value]
  ttl             = 300
  allow_overwrite = true
}

resource "aws_acm_certificate_validation" "web" {
  count = local.web_own_host ? 1 : 0

  certificate_arn         = aws_acm_certificate.web[0].arn
  validation_record_fqdns = var.route53_zone_id == null ? null : [for r in aws_route53_record.web_certificate_validation : r.fqdn]
}

resource "aws_lb_listener_certificate" "web" {
  count = local.web_own_host ? 1 : 0

  listener_arn    = aws_lb_listener.https.arn
  certificate_arn = aws_acm_certificate_validation.web[0].certificate_arn
}

resource "aws_route53_record" "web" {
  count = local.web_own_host && var.route53_zone_id != null ? 1 : 0

  zone_id = var.route53_zone_id
  name    = local.web_host
  type    = "A"

  alias {
    name                   = aws_lb.this.dns_name
    zone_id                = aws_lb.this.zone_id
    evaluate_target_health = true
  }
}

# After Zitadel's rules (1-3), before the API's same-host rule (10).
resource "aws_lb_listener_rule" "web" {
  count = local.web_own_host ? 1 : 0

  listener_arn = aws_lb_listener.https.arn
  priority     = 5

  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.web[0].arn
  }

  condition {
    host_header {
      values = [local.web_host]
    }
  }

  # The host's certificate must be on the listener first.
  depends_on = [aws_lb_listener_certificate.web]
}
