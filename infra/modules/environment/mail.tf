# Email through Amazon SES (decisions 0022 and 0028). The SES identity,
# configuration set, SNS topic and SQS queue are set up by a person, as
# docs/decisions/0028-ses.md describes; this file gives the worker their
# names and the permissions to use them, and the API the sending address.

locals {
  mail_on = var.mail != null

  # The worker's mail settings, empty when mail is off.
  # PUBLIC_API_URL and WEB_URL, for the links, are set in services.tf.
  worker_mail_environment = local.mail_on ? {
    MAIL_FROM             = var.mail.from
    SES_REGION            = local.region
    SES_CONFIGURATION_SET = var.mail.configuration_set
    SES_EVENTS_TOPIC_ARN  = var.mail.events_topic_arn
    SES_EVENTS_QUEUE_URL  = var.mail.events_queue_url
    MAIL_TRACK_CLICKS     = tostring(var.mail.track_clicks)
    SENDING_DOMAINS       = tostring(var.mail.workspace_domains)
  } : {}

  # Workspaces' own sending domains (decision 0091): the worker makes SES
  # identities tagged with this environment, and touches no other.
  workspace_domains_on = local.mail_on && try(var.mail.workspace_domains, false)

  # The API only needs to know that sending is on, and whether clicks
  # are counted, which it reports to the web app (decision 0061).
  api_mail_environment = local.mail_on ? {
    MAIL_FROM         = var.mail.from
    MAIL_TRACK_CLICKS = tostring(var.mail.track_clicks)
    SENDING_DOMAINS   = tostring(var.mail.workspace_domains)
  } : {}
}

# Send from the platform's address only, through the identity and the
# configuration set; read and delete SES's events from the queue. With
# workspace_domains, also make, read and delete the identities of
# workspaces' own domains, and send from them: only identities tagged
# with this environment, so staging never reaches production's.
data "aws_iam_policy_document" "worker_mail" {
  count = local.mail_on && var.worker_enabled ? 1 : 0

  statement {
    sid       = "SendFromThePlatformAddress"
    actions   = ["ses:SendEmail", "ses:SendRawEmail"]
    resources = ["arn:aws:ses:${local.region}:${local.account_id}:identity/${var.mail.identity}"]
    condition {
      test     = "StringEquals"
      variable = "ses:FromAddress"
      values   = [var.mail.from]
    }
  }

  # Every message goes through the configuration set; the identity it is
  # sent from is what the statements around this one limit.
  statement {
    sid       = "UseTheConfigurationSet"
    actions   = local.workspace_domains_on ? ["ses:SendEmail", "ses:SendRawEmail", "ses:PutEmailIdentityConfigurationSetAttributes"] : ["ses:SendEmail", "ses:SendRawEmail"]
    resources = ["arn:aws:ses:${local.region}:${local.account_id}:configuration-set/${var.mail.configuration_set}"]
  }

  dynamic "statement" {
    for_each = local.workspace_domains_on ? [1] : []
    content {
      sid = "MakeWorkspaceIdentities"
      # Tagging is part of making: SES asks for both. Only an identity with
      # no environment tag yet may be tagged, so one made by another
      # environment, or Writ's own (tagged writ-environment = platform,
      # runbook), cannot be taken over by re-tagging it.
      actions   = ["ses:CreateEmailIdentity", "ses:TagResource"]
      resources = ["arn:aws:ses:${local.region}:${local.account_id}:identity/*"]
      condition {
        test     = "StringEquals"
        variable = "aws:RequestTag/writ-environment"
        values   = [var.environment]
      }
      condition {
        test     = "ForAllValues:StringEquals"
        variable = "aws:TagKeys"
        values   = ["writ-environment", "writ-workspace"]
      }
      condition {
        test     = "Null"
        variable = "aws:ResourceTag/writ-environment"
        values   = ["true"]
      }
    }
  }

  dynamic "statement" {
    for_each = local.workspace_domains_on ? [1] : []
    content {
      sid = "WorkWorkspaceIdentities"
      actions = [
        "ses:GetEmailIdentity", "ses:DeleteEmailIdentity", "ses:PutEmailIdentityMailFromAttributes",
        "ses:PutEmailIdentityConfigurationSetAttributes", "ses:SendEmail", "ses:SendRawEmail",
      ]
      resources = ["arn:aws:ses:${local.region}:${local.account_id}:identity/*"]
      condition {
        test     = "StringEquals"
        variable = "aws:ResourceTag/writ-environment"
        values   = [var.environment]
      }
    }
  }

  statement {
    sid       = "ReadSesEvents"
    actions   = ["sqs:ReceiveMessage", "sqs:DeleteMessage"]
    resources = [var.mail.events_queue_arn]
  }
}

resource "aws_iam_role_policy" "worker_mail" {
  count = local.mail_on && var.worker_enabled ? 1 : 0

  name   = "send-mail"
  role   = module.worker[0].task_role_name
  policy = data.aws_iam_policy_document.worker_mail[0].json
}
