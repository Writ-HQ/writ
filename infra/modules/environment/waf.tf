# A web application firewall on the load balancer (issue #80): an AWS WAF
# regional web ACL with AWS's managed rule groups and a rate-based rule,
# logging what it blocks or counts to CloudWatch Logs.
#
# waf_mode = "count" makes every rule count instead of block, to watch
# real traffic before blocking it (staging starts there); "block" is the
# default. waf_enabled = false removes the firewall.
#
# Legitimate traffic it must not stop, and how it is kept working:
#
# - The Meta webhook (POST /v1/webhooks/meta) carries what constituents
#   write, as JSON, in batches that can pass 8 KB. Meta cannot be asked to
#   change a message, and it gives up on a webhook that keeps failing.
#   The API checks Meta's signature (X-Hub-Signature-256) before reading
#   anything, so the core and SQL injection rule groups skip this path;
#   the IP reputation, known bad inputs and rate rules still apply.
# - CSV uploads (POST /v1/tenants/{id}/imports, and the web app's import
#   page, whose server action carries the file) are up to 5 MB of names
#   and addresses, which body rules misread. Owners and admins only, the
#   file is treated as data; the same two rule groups skip these paths.
# - Large bodies: the core rule set blocks any body over 8 KB
#   (SizeRestrictions_BODY), but a mailing draft holds 50,000 characters
#   and a long French note passes 8 KB. That rule only counts here, and
#   the OversizeBody rule below blocks what it labels except on the
#   signed-in paths (/v1/tenants/..., the web app's /en/app and /fr/app)
#   and the webhook. The API refuses those without a valid token before
#   reading the body, and enforces each field's own limit. The public
#   endpoints (signup, unsubscribe, invitations) keep the 8 KB limit.
# - One-click unsubscribe (POST /v1/unsubscribe, RFC 8058) is sent by
#   mail providers' servers, which need not send a User-Agent. The core
#   rule set's NoUserAgent_HEADER only counts, and the NoUserAgent rule
#   below blocks what it labels except on that path.
# - The web app's server calls the API through the load balancer from
#   the NAT gateway's address, on behalf of every signed-in user at once;
#   the rate-based rule does not count those requests.
# - SES bounces and complaints reach the worker through SNS and SQS: the
#   worker polls the queue, nothing comes through the load balancer.
# - Sign-in on Zitadel's host (decision 0033): passwords, codes and the
#   console's binary bodies, which the body-inspecting groups may misread.
#   They skip that host unless zitadel_waf_body_rules is "inspect"
#   (staging, in count mode, to review); a tighter rate rule
#   (AuthRateLimit) applies to its token endpoint and login UI instead.
# - Health checks come from the load balancer itself, not through WAF.
#
# A rule group's body rules see only the first 8 KB of a body on an
# Application Load Balancer.

locals {
  waf_on    = var.waf_enabled
  waf_count = var.waf_mode == "count"

  waf_uuid = "[0-9a-fA-F-]{36}"

  # Skipped by the core and SQL injection rule groups. Anchored and
  # untransformed: an encoded variant of a path does not match, so it is
  # inspected like any other request.
  waf_uninspected_body_paths = [
    "^/v1/webhooks/meta$",
    "^/v1/tenants/${local.waf_uuid}/imports$",
    "^/(en|fr)/app/contacts/import$",
  ]

  # Bodies over 8 KB are allowed here, and only here.
  waf_large_body_paths = [
    "^/v1/tenants/${local.waf_uuid}/",
    "^/v1/webhooks/meta$",
    "^/(en|fr)/app(/.*)?$",
  ]

  # Name, priority and rule group of each AWS managed rule group, in order.
  waf_managed_rule_groups = {
    AmazonIpReputationList = { priority = 10, name = "AWSManagedRulesAmazonIpReputationList" }
    KnownBadInputs         = { priority = 20, name = "AWSManagedRulesKnownBadInputsRuleSet" }
    CommonRuleSet          = { priority = 30, name = "AWSManagedRulesCommonRuleSet" }
    SQLiRuleSet            = { priority = 40, name = "AWSManagedRulesSQLiRuleSet" }
  }
  # The groups that skip waf_uninspected_body_paths.
  waf_scoped_rule_groups = ["CommonRuleSet", "SQLiRuleSet"]
  # Rules of the core rule set that only label, so that the rules after it
  # decide (see above).
  waf_core_rules_counted = ["SizeRestrictions_BODY", "NoUserAgent_HEADER"]

  # Zitadel's host (decision 0033). The body-inspecting groups may misread
  # passwords and the console's binary Connect bodies, and a false
  # positive locks people out of everything. With
  # zitadel_waf_body_rules = "skip" they leave the host alone; staging
  # inspects it in count mode to find out what they would block. The
  # AuthRateLimit rule limits guessing either way.
  waf_skip_auth_host = local.waf_on && local.zitadel_on && var.zitadel_waf_body_rules == "skip"
  waf_auth_rate_on   = local.waf_on && local.zitadel_on
  waf_auth_post_paths = [
    "/oauth/v2/token",
    "${local.zitadel_login_path}/",
  ]
}

resource "aws_wafv2_regex_pattern_set" "uninspected_body_paths" {
  count = local.waf_on ? 1 : 0

  name        = "${local.name}-uninspected-body-paths"
  description = "Signed webhook and CSV uploads: skipped by the core and SQL injection rule groups"
  scope       = "REGIONAL"

  dynamic "regular_expression" {
    for_each = local.waf_uninspected_body_paths
    content {
      regex_string = regular_expression.value
    }
  }
}

resource "aws_wafv2_regex_pattern_set" "large_body_paths" {
  count = local.waf_on ? 1 : 0

  name        = "${local.name}-large-body-paths"
  description = "Signed-in paths and the webhook, where bodies may exceed 8 KB"
  scope       = "REGIONAL"

  dynamic "regular_expression" {
    for_each = local.waf_large_body_paths
    content {
      regex_string = regular_expression.value
    }
  }
}

# The NAT gateways' addresses, from which the web app's server calls the
# API.
resource "aws_wafv2_ip_set" "nat" {
  count = local.waf_on ? 1 : 0

  name               = "${local.name}-nat"
  description        = "The environment's own NAT gateways"
  scope              = "REGIONAL"
  ip_address_version = "IPV4"
  addresses          = [for ip in module.network.nat_public_ips : "${ip}/32"]
}

resource "aws_wafv2_web_acl" "this" {
  count = local.waf_on ? 1 : 0

  name        = local.name
  description = "Writ ${var.environment}: in front of the load balancer"
  scope       = "REGIONAL"

  default_action {
    allow {}
  }

  # Per client address, over five minutes. A constituency office shares
  # one address among its staff, so the limit is generous; the API's own
  # rate limiting (Redis) is per user.
  rule {
    name     = "RateLimit"
    priority = 0

    action {
      dynamic "block" {
        for_each = local.waf_count ? [] : [1]
        content {}
      }
      dynamic "count" {
        for_each = local.waf_count ? [1] : []
        content {}
      }
    }

    statement {
      rate_based_statement {
        limit                 = var.waf_rate_limit
        evaluation_window_sec = 300
        aggregate_key_type    = "IP"

        scope_down_statement {
          not_statement {
            statement {
              ip_set_reference_statement {
                arn = aws_wafv2_ip_set.nat[0].arn
              }
            }
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "${local.name}-RateLimit"
      sampled_requests_enabled   = true
    }
  }

  # POSTs to Zitadel's token endpoint and login UI (password, code and
  # second-factor checks), per client address over five minutes. The NAT
  # addresses are left out: the web app's server refreshes every signed-in
  # user's tokens from them.
  dynamic "rule" {
    for_each = local.waf_auth_rate_on ? [1] : []
    content {
      name     = "AuthRateLimit"
      priority = 1

      action {
        dynamic "block" {
          for_each = local.waf_count ? [] : [1]
          content {}
        }
        dynamic "count" {
          for_each = local.waf_count ? [1] : []
          content {}
        }
      }

      statement {
        rate_based_statement {
          limit                 = var.zitadel_waf_rate_limit
          evaluation_window_sec = 300
          aggregate_key_type    = "IP"

          scope_down_statement {
            and_statement {
              statement {
                byte_match_statement {
                  search_string         = local.zitadel_host
                  positional_constraint = "EXACTLY"
                  field_to_match {
                    single_header {
                      name = "host"
                    }
                  }
                  text_transformation {
                    priority = 0
                    type     = "LOWERCASE"
                  }
                }
              }
              statement {
                byte_match_statement {
                  search_string         = "POST"
                  positional_constraint = "EXACTLY"
                  field_to_match {
                    method {}
                  }
                  text_transformation {
                    priority = 0
                    type     = "NONE"
                  }
                }
              }
              statement {
                or_statement {
                  dynamic "statement" {
                    for_each = local.waf_auth_post_paths
                    content {
                      byte_match_statement {
                        search_string         = statement.value
                        positional_constraint = "STARTS_WITH"
                        field_to_match {
                          uri_path {}
                        }
                        text_transformation {
                          priority = 0
                          type     = "NONE"
                        }
                      }
                    }
                  }
                }
              }
              statement {
                not_statement {
                  statement {
                    ip_set_reference_statement {
                      arn = aws_wafv2_ip_set.nat[0].arn
                    }
                  }
                }
              }
            }
          }
        }
      }

      visibility_config {
        cloudwatch_metrics_enabled = true
        metric_name                = "${local.name}-AuthRateLimit"
        sampled_requests_enabled   = true
      }
    }
  }

  dynamic "rule" {
    for_each = local.waf_managed_rule_groups
    content {
      name     = rule.key
      priority = rule.value.priority

      override_action {
        dynamic "none" {
          for_each = local.waf_count ? [] : [1]
          content {}
        }
        dynamic "count" {
          for_each = local.waf_count ? [1] : []
          content {}
        }
      }

      statement {
        managed_rule_group_statement {
          vendor_name = "AWS"
          name        = rule.value.name

          dynamic "rule_action_override" {
            for_each = rule.key == "CommonRuleSet" ? local.waf_core_rules_counted : []
            content {
              name = rule_action_override.value
              action_to_use {
                count {}
              }
            }
          }

          dynamic "scope_down_statement" {
            for_each = contains(local.waf_scoped_rule_groups, rule.key) ? [1] : []
            content {
              not_statement {
                statement {
                  # The webhook and upload paths.
                  dynamic "regex_pattern_set_reference_statement" {
                    for_each = local.waf_skip_auth_host ? [] : [1]
                    content {
                      arn = aws_wafv2_regex_pattern_set.uninspected_body_paths[0].arn
                      field_to_match {
                        uri_path {}
                      }
                      text_transformation {
                        priority = 0
                        type     = "NONE"
                      }
                    }
                  }

                  # Those paths, or anything for Zitadel's host
                  # (zitadel_waf_body_rules = "skip").
                  dynamic "or_statement" {
                    for_each = local.waf_skip_auth_host ? [1] : []
                    content {
                      statement {
                        regex_pattern_set_reference_statement {
                          arn = aws_wafv2_regex_pattern_set.uninspected_body_paths[0].arn
                          field_to_match {
                            uri_path {}
                          }
                          text_transformation {
                            priority = 0
                            type     = "NONE"
                          }
                        }
                      }
                      statement {
                        byte_match_statement {
                          search_string         = local.zitadel_host
                          positional_constraint = "EXACTLY"
                          field_to_match {
                            single_header {
                              name = "host"
                            }
                          }
                          text_transformation {
                            priority = 0
                            type     = "LOWERCASE"
                          }
                        }
                      }
                    }
                  }
                }
              }
            }
          }
        }
      }

      visibility_config {
        cloudwatch_metrics_enabled = true
        metric_name                = "${local.name}-${rule.key}"
        sampled_requests_enabled   = true
      }
    }
  }

  # Bodies over 8 KB, labelled by the core rule set, outside the paths
  # that may send them.
  rule {
    name     = "OversizeBody"
    priority = 50

    action {
      dynamic "block" {
        for_each = local.waf_count ? [] : [1]
        content {}
      }
      dynamic "count" {
        for_each = local.waf_count ? [1] : []
        content {}
      }
    }

    statement {
      and_statement {
        statement {
          label_match_statement {
            scope = "LABEL"
            key   = "awswaf:managed:aws:core-rule-set:SizeRestrictions_Body"
          }
        }
        statement {
          not_statement {
            statement {
              regex_pattern_set_reference_statement {
                arn = aws_wafv2_regex_pattern_set.large_body_paths[0].arn
                field_to_match {
                  uri_path {}
                }
                text_transformation {
                  priority = 0
                  type     = "NONE"
                }
              }
            }
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "${local.name}-OversizeBody"
      sampled_requests_enabled   = true
    }
  }

  # Requests without a User-Agent, labelled by the core rule set, except
  # one-click unsubscribes.
  rule {
    name     = "NoUserAgent"
    priority = 60

    action {
      dynamic "block" {
        for_each = local.waf_count ? [] : [1]
        content {}
      }
      dynamic "count" {
        for_each = local.waf_count ? [1] : []
        content {}
      }
    }

    statement {
      and_statement {
        statement {
          label_match_statement {
            scope = "LABEL"
            key   = "awswaf:managed:aws:core-rule-set:NoUserAgent_Header"
          }
        }
        statement {
          not_statement {
            statement {
              byte_match_statement {
                search_string         = "/v1/unsubscribe"
                positional_constraint = "EXACTLY"
                field_to_match {
                  uri_path {}
                }
                text_transformation {
                  priority = 0
                  type     = "NONE"
                }
              }
            }
          }
        }
      }
    }

    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "${local.name}-NoUserAgent"
      sampled_requests_enabled   = true
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = local.name
    sampled_requests_enabled   = true
  }
}

resource "aws_wafv2_web_acl_association" "alb" {
  count = local.waf_on ? 1 : 0

  resource_arn = aws_lb.this.arn
  web_acl_arn  = aws_wafv2_web_acl.this[0].arn
}

# --- Logging ---------------------------------------------------------------
#
# To CloudWatch Logs rather than S3: no second bucket and policy to run,
# the WAF console's logging insights work on it, Logs Insights queries it
# in place, and the volume is small because only requests a rule blocked
# or counted are kept (the load balancer's access logs have every
# request). The log group must be named aws-waf-logs-*.
#
# The logs are personal data: each record has the client's IP address
# and the request's headers. The Authorization and Cookie headers (access
# tokens and the web session) and the query string (unsubscribe tokens,
# Meta's verify token) are redacted before they are written.

resource "aws_cloudwatch_log_group" "waf" {
  count = local.waf_on ? 1 : 0

  name              = "aws-waf-logs-${local.name}"
  retention_in_days = var.waf_log_retention_days
}

# Lets the log delivery service write, as AWS WAF would otherwise add to
# a shared account-wide policy that can grow past its size limit.
data "aws_iam_policy_document" "waf_logs" {
  count = local.waf_on ? 1 : 0

  statement {
    sid       = "WAFLogDelivery"
    effect    = "Allow"
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["${aws_cloudwatch_log_group.waf[0].arn}:*"]
    principals {
      type        = "Service"
      identifiers = ["delivery.logs.amazonaws.com"]
    }
    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = ["arn:aws:logs:${local.region}:${local.account_id}:*"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
  }
}

resource "aws_cloudwatch_log_resource_policy" "waf" {
  count = local.waf_on ? 1 : 0

  policy_name     = "${local.name}-waf-logs"
  policy_document = data.aws_iam_policy_document.waf_logs[0].json
}

resource "aws_wafv2_web_acl_logging_configuration" "this" {
  count = local.waf_on ? 1 : 0

  resource_arn            = aws_wafv2_web_acl.this[0].arn
  log_destination_configs = [aws_cloudwatch_log_group.waf[0].arn]

  redacted_fields {
    single_header {
      name = "authorization"
    }
  }
  redacted_fields {
    single_header {
      name = "cookie"
    }
  }
  redacted_fields {
    query_string {}
  }

  # Keep what a rule blocked or counted; drop the rest.
  logging_filter {
    default_behavior = "DROP"

    filter {
      behavior    = "KEEP"
      requirement = "MEETS_ANY"
      condition {
        action_condition {
          action = "BLOCK"
        }
      }
      condition {
        action_condition {
          action = "COUNT"
        }
      }
      condition {
        action_condition {
          action = "EXCLUDED_AS_COUNT"
        }
      }
    }
  }

  depends_on = [aws_cloudwatch_log_resource_policy.waf]
}
