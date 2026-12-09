# Zitadel's host name on the environment's load balancer (decision 0033):
# its own certificate, added to the HTTPS listener (SNI) beside the API's,
# and three rules ahead of the API's, by host:
#
#   1  auth host, /ui/v2/login and below  -> the login UI (port 3000)
#   2  auth host, exactly /               -> redirect to /ui/v2/login/
#   3  auth host, anything else           -> Zitadel's API (port 8080)
#
# The target groups speak HTTP/1.1. A target group with protocol version
# HTTP/2 or gRPC refuses HTTP/1.1 requests, and browsers and OIDC clients
# may send those. Zitadel answers HTTP/1.1 for everything Writ uses (OIDC,
# the console, the login UI). Native gRPC clients from outside are not
# served (decision 0033); the login UI reaches the API inside its task.

locals {
  zitadel_zone_id = local.zitadel_on ? try(coalesce(var.zitadel_route53_zone_id, var.route53_zone_id), null) : null
}

resource "aws_acm_certificate" "zitadel" {
  count = local.zitadel_on ? 1 : 0

  domain_name       = local.zitadel_host
  validation_method = "DNS"

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_route53_record" "zitadel_certificate_validation" {
  for_each = local.zitadel_on && local.zitadel_zone_id != null ? {
    (local.zitadel_host) = one(aws_acm_certificate.zitadel[0].domain_validation_options)
  } : {}

  zone_id         = local.zitadel_zone_id
  name            = each.value.resource_record_name
  type            = each.value.resource_record_type
  records         = [each.value.resource_record_value]
  ttl             = 300
  allow_overwrite = true
}

resource "aws_acm_certificate_validation" "zitadel" {
  count = local.zitadel_on ? 1 : 0

  certificate_arn         = aws_acm_certificate.zitadel[0].arn
  validation_record_fqdns = local.zitadel_zone_id == null ? null : [for r in aws_route53_record.zitadel_certificate_validation : r.fqdn]
}

resource "aws_lb_listener_certificate" "zitadel" {
  count = local.zitadel_on ? 1 : 0

  listener_arn    = aws_lb_listener.https.arn
  certificate_arn = aws_acm_certificate_validation.zitadel[0].certificate_arn
}

resource "aws_route53_record" "zitadel" {
  count = local.zitadel_on && local.zitadel_zone_id != null ? 1 : 0

  zone_id = local.zitadel_zone_id
  name    = local.zitadel_host
  type    = "A"

  alias {
    name                   = aws_lb.this.dns_name
    zone_id                = aws_lb.this.zone_id
    evaluate_target_health = true
  }
}

resource "aws_lb_target_group" "zitadel" {
  count = local.zitadel_on ? 1 : 0

  name             = local.zitadel_workloads.service
  vpc_id           = module.network.vpc_id
  port             = local.zitadel_port
  protocol         = "HTTP"
  protocol_version = "HTTP1"
  target_type      = "ip"

  deregistration_delay = 30

  # Zitadel's readiness endpoint: the database is reachable and the
  # projections are running. To confirm on the first apply that it
  # answers 200 to the load balancer, which sends the task's address as
  # Host, not the instance's name (docs/runbooks/zitadel.md).
  health_check {
    path                = "/debug/ready"
    matcher             = "200"
    interval            = 15
    timeout             = 5
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }
}

resource "aws_lb_target_group" "zitadel_login" {
  count = local.zitadel_on ? 1 : 0

  name             = "${local.zitadel_workloads.service}-login"
  vpc_id           = module.network.vpc_id
  port             = local.zitadel_login_port
  protocol         = "HTTP"
  protocol_version = "HTTP1"
  target_type      = "ip"

  deregistration_delay = 30

  # The login UI's readiness: it has its cookie secret and reaches the API.
  health_check {
    path                = "${local.zitadel_login_path}/ready"
    matcher             = "200"
    interval            = 15
    timeout             = 10
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }
}

resource "aws_lb_listener_rule" "zitadel" {
  for_each = local.zitadel_on ? {
    login = { priority = 1, paths = [local.zitadel_login_path, "${local.zitadel_login_path}/*"] }
    root  = { priority = 2, paths = ["/"] }
    api   = { priority = 3, paths = [] }
  } : {}

  listener_arn = aws_lb_listener.https.arn
  priority     = each.value.priority

  dynamic "action" {
    for_each = each.key == "root" ? [] : [1]
    content {
      type             = "forward"
      target_group_arn = each.key == "login" ? aws_lb_target_group.zitadel_login[0].arn : aws_lb_target_group.zitadel[0].arn
    }
  }

  dynamic "action" {
    for_each = each.key == "root" ? [1] : []
    content {
      type = "redirect"
      redirect {
        path        = "${local.zitadel_login_path}/"
        status_code = "HTTP_302"
      }
    }
  }

  condition {
    host_header {
      values = [local.zitadel_host]
    }
  }

  dynamic "condition" {
    for_each = length(each.value.paths) > 0 ? [each.value.paths] : []
    content {
      path_pattern {
        values = condition.value
      }
    }
  }

  # The host's certificate must be on the listener first.
  depends_on = [aws_lb_listener_certificate.zitadel]
}
