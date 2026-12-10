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
  } : {}

  # The API only needs to know that sending is on, and whether clicks
  # are counted, which it reports to the web app (decision 0061).
  api_mail_environment = local.mail_on ? {
    MAIL_FROM         = var.mail.from
    MAIL_TRACK_CLICKS = tostring(var.mail.track_clicks)
  } : {}
}

# Send from the platform's address only, through the identity and the
# configuration set; read and delete SES's events from the queue.
data "aws_iam_policy_document" "worker_mail" {
  count = local.mail_on && var.worker_enabled ? 1 : 0

  statement {
    sid     = "SendFromThePlatformAddress"
    actions = ["ses:SendEmail", "ses:SendRawEmail"]
    resources = [
      "arn:aws:ses:${local.region}:${local.account_id}:identity/${var.mail.identity}",
      "arn:aws:ses:${local.region}:${local.account_id}:configuration-set/${var.mail.configuration_set}",
    ]
    condition {
      test     = "StringEquals"
      variable = "ses:FromAddress"
      values   = [var.mail.from]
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
