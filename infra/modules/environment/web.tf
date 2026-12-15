# The web app on the environment's load balancer (decision 0081). With
# web_url on another host than the API's (app.staging.<domain> beside
# api.staging.<domain>), that host gets its own certificate on the HTTPS
# listener (SNI), a DNS record, and a rule ahead of the API's that sends
# it to the web service; every other host stays the API's. With web_url
# unset or on the API's own host, the older layout stays: the web app is
# the default and /v1/* goes to the API (alb.tf).
#
# web_url's host may have its DNS outside Route 53 (web_dns_external, such
# as www.<domain> at another DNS provider; decision 0083): its certificate
# is then validated by records a person adds there (output web.dns), and
# the apply waits for it. Hosts in web_redirect_hosts (an earlier address)
# get their own certificate and DNS in Route 53 and are sent to web_url
# with a 301, path and query kept: sign-in works on one origin only.
# Hosts in web_redirect_hosts_external are sent there too, but their DNS
# is in another zone (such as the bare <base_domain> beside staging's
# zone): a person adds the records in output web.redirect_dns.

locals {
  # web_url's host, without a port.
  web_host     = var.web_enabled && var.web_url != null ? split(":", trimprefix(var.web_url, "https://"))[0] : null
  web_own_host = local.web_host != null && local.web_host != var.domain_name

  # Every host that needs its own certificate, and whether Terraform makes
  # its DNS records in Route 53.
  web_tls_hosts = merge(
    local.web_own_host ? { (local.web_host) = !var.web_dns_external } : {},
    local.web_host != null ? { for h in var.web_redirect_hosts : h => true } : {},
    local.web_host != null ? { for h in var.web_redirect_hosts_external : h => false } : {},
  )
  web_all_redirect_hosts = concat(var.web_redirect_hosts, var.web_redirect_hosts_external)
  web_route53_hosts      = var.route53_zone_id == null ? {} : { for h, r53 in local.web_tls_hosts : h => r53 if r53 }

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
  for_each = local.web_tls_hosts

  domain_name       = each.key
  validation_method = "DNS"

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_route53_record" "web_certificate_validation" {
  for_each = { for h, _ in local.web_route53_hosts : h => one(aws_acm_certificate.web[h].domain_validation_options) }

  zone_id         = var.route53_zone_id
  name            = each.value.resource_record_name
  type            = each.value.resource_record_type
  records         = [each.value.resource_record_value]
  ttl             = 300
  allow_overwrite = true
}

# For a host whose DNS is elsewhere, this waits (up to 75 minutes) until
# a person has added the record in output web.dns and ACM has seen it.
resource "aws_acm_certificate_validation" "web" {
  for_each = local.web_tls_hosts

  certificate_arn         = aws_acm_certificate.web[each.key].arn
  validation_record_fqdns = contains(keys(local.web_route53_hosts), each.key) ? [aws_route53_record.web_certificate_validation[each.key].fqdn] : null
}

resource "aws_lb_listener_certificate" "web" {
  for_each = local.web_tls_hosts

  listener_arn    = aws_lb_listener.https.arn
  certificate_arn = aws_acm_certificate_validation.web[each.key].certificate_arn
}

resource "aws_route53_record" "web" {
  for_each = local.web_route53_hosts

  zone_id = var.route53_zone_id
  name    = each.key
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

# Earlier addresses go to web_url, keeping the path and query.
resource "aws_lb_listener_rule" "web_redirect" {
  count = local.web_host != null && length(local.web_all_redirect_hosts) > 0 ? 1 : 0

  listener_arn = aws_lb_listener.https.arn
  priority     = 6

  action {
    type = "redirect"

    redirect {
      host        = local.web_host
      port        = "443"
      protocol    = "HTTPS"
      path        = "/#{path}"
      query       = "#{query}"
      status_code = "HTTP_301"
    }
  }

  condition {
    host_header {
      values = local.web_all_redirect_hosts
    }
  }

  depends_on = [aws_lb_listener_certificate.web]
}
