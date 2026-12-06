# Email forwarded to cases (decision 0037). A member forwards a
# constituent's email to their office's secret address at the receiving
# domain. SES receives it in this region: a receipt rule, for the domain
# only, requires TLS, scans for spam and viruses, writes the message to
# the inbound bucket and tells an SNS topic; the topic feeds a queue the
# worker reads (package mailin). The worker reads the message, files it
# (or refuses it) and deletes it from the bucket.
#
# A person verifies the domain in SES, points its MX record at
# inbound-smtp.<region>.amazonaws.com, and makes the rule set active (an
# account has one active rule set per region, which Terraform does not
# take over); docs/before-launch.md lists the steps.
#
# The bucket is private, encrypted (SSE-S3), keeps no versions, and
# forgets everything after a day. The notification carries the message's
# headers, so the queue is encrypted too and the topic is only SES's.

locals {
  inbound_on     = var.inbound != null
  inbound_bucket = "${local.name}-inbound-${local.account_id}"
  inbound_rule   = "${local.name}-cases"

  # The API shows the address; the worker takes the mail in.
  api_inbound_environment = local.inbound_on ? { INBOUND_DOMAIN = var.inbound.domain } : {}
  worker_inbound_environment = local.inbound_on ? {
    INBOUND_DOMAIN    = var.inbound.domain
    INBOUND_QUEUE_URL = aws_sqs_queue.inbound[0].url
    INBOUND_TOPIC_ARN = aws_sns_topic.inbound[0].arn
    INBOUND_BUCKET    = aws_s3_bucket.inbound[0].bucket
  } : {}
}

resource "aws_s3_bucket" "inbound" {
  count  = local.inbound_on ? 1 : 0
  bucket = local.inbound_bucket
}

resource "aws_s3_bucket_public_access_block" "inbound" {
  count  = local.inbound_on ? 1 : 0
  bucket = aws_s3_bucket.inbound[0].id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "inbound" {
  count  = local.inbound_on ? 1 : 0
  bucket = aws_s3_bucket.inbound[0].id

  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "inbound" {
  count  = local.inbound_on ? 1 : 0
  bucket = aws_s3_bucket.inbound[0].id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# The worker deletes each message once handled; this is the backstop.
resource "aws_s3_bucket_lifecycle_configuration" "inbound" {
  count  = local.inbound_on ? 1 : 0
  bucket = aws_s3_bucket.inbound[0].id

  rule {
    id     = "everything"
    status = "Enabled"
    filter {}
    expiration {
      days = 1
    }
    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

# SES writes for this account's rule only; nothing but TLS.
data "aws_iam_policy_document" "inbound_bucket" {
  count = local.inbound_on ? 1 : 0

  statement {
    sid       = "SesWritesReceivedMail"
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.inbound[0].arn}/*"]
    principals {
      type        = "Service"
      identifiers = ["ses.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = ["arn:aws:ses:${local.region}:${local.account_id}:receipt-rule-set/${local.inbound_rule}:receipt-rule/${local.inbound_rule}"]
    }
  }

  statement {
    sid       = "OnlyTLS"
    effect    = "Deny"
    actions   = ["s3:*"]
    resources = [aws_s3_bucket.inbound[0].arn, "${aws_s3_bucket.inbound[0].arn}/*"]
    principals {
      type        = "*"
      identifiers = ["*"]
    }
    condition {
      test     = "Bool"
      variable = "aws:SecureTransport"
      values   = ["false"]
    }
  }
}

resource "aws_s3_bucket_policy" "inbound" {
  count  = local.inbound_on ? 1 : 0
  bucket = aws_s3_bucket.inbound[0].id
  policy = data.aws_iam_policy_document.inbound_bucket[0].json

  depends_on = [aws_s3_bucket_public_access_block.inbound]
}

resource "aws_sns_topic" "inbound" {
  count = local.inbound_on ? 1 : 0
  name  = "${local.name}-inbound"
}

data "aws_iam_policy_document" "inbound_topic" {
  count = local.inbound_on ? 1 : 0

  statement {
    sid       = "SesPublishes"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.inbound[0].arn]
    principals {
      type        = "Service"
      identifiers = ["ses.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
  }
}

resource "aws_sns_topic_policy" "inbound" {
  count  = local.inbound_on ? 1 : 0
  arn    = aws_sns_topic.inbound[0].arn
  policy = data.aws_iam_policy_document.inbound_topic[0].json
}

resource "aws_sqs_queue" "inbound_dead" {
  count                     = local.inbound_on ? 1 : 0
  name                      = "${local.name}-inbound-dead"
  sqs_managed_sse_enabled   = true
  message_retention_seconds = 86400 # the bucket forgets the message after a day
}

resource "aws_sqs_queue" "inbound" {
  count                      = local.inbound_on ? 1 : 0
  name                       = "${local.name}-inbound"
  sqs_managed_sse_enabled    = true
  message_retention_seconds  = 86400
  visibility_timeout_seconds = 120
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.inbound_dead[0].arn
    maxReceiveCount     = 5
  })
}

# Only the topic may send to the queue.
data "aws_iam_policy_document" "inbound_queue" {
  count = local.inbound_on ? 1 : 0

  statement {
    sid       = "InboundTopic"
    actions   = ["sqs:SendMessage"]
    resources = [aws_sqs_queue.inbound[0].arn]
    principals {
      type        = "Service"
      identifiers = ["sns.amazonaws.com"]
    }
    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [aws_sns_topic.inbound[0].arn]
    }
  }
}

resource "aws_sqs_queue_policy" "inbound" {
  count     = local.inbound_on ? 1 : 0
  queue_url = aws_sqs_queue.inbound[0].id
  policy    = data.aws_iam_policy_document.inbound_queue[0].json
}

# Not raw: the worker checks SNS's signature on each notification.
resource "aws_sns_topic_subscription" "inbound" {
  count                = local.inbound_on ? 1 : 0
  topic_arn            = aws_sns_topic.inbound[0].arn
  protocol             = "sqs"
  endpoint             = aws_sqs_queue.inbound[0].arn
  raw_message_delivery = false
}

resource "aws_ses_receipt_rule_set" "inbound" {
  count         = local.inbound_on ? 1 : 0
  rule_set_name = local.inbound_rule
}

resource "aws_ses_receipt_rule" "inbound" {
  count         = local.inbound_on ? 1 : 0
  name          = local.inbound_rule
  rule_set_name = aws_ses_receipt_rule_set.inbound[0].rule_set_name
  recipients    = [var.inbound.domain]
  enabled       = true
  scan_enabled  = true
  tls_policy    = "Require"

  s3_action {
    position    = 1
    bucket_name = aws_s3_bucket.inbound[0].bucket
    topic_arn   = aws_sns_topic.inbound[0].arn
  }

  depends_on = [aws_s3_bucket_policy.inbound, aws_sns_topic_policy.inbound]
}

# The worker reads the queue, and reads and deletes the messages.
data "aws_iam_policy_document" "worker_inbound" {
  count = local.inbound_on && var.worker_enabled ? 1 : 0

  statement {
    sid       = "ReadInboundQueue"
    actions   = ["sqs:ReceiveMessage", "sqs:DeleteMessage"]
    resources = [aws_sqs_queue.inbound[0].arn]
  }

  statement {
    sid       = "ReadReceivedMail"
    actions   = ["s3:GetObject", "s3:DeleteObject"]
    resources = ["${aws_s3_bucket.inbound[0].arn}/*"]
  }
}

resource "aws_iam_role_policy" "worker_inbound" {
  count  = local.inbound_on && var.worker_enabled ? 1 : 0
  name   = "inbound-mail"
  role   = module.worker[0].task_role_name
  policy = data.aws_iam_policy_document.worker_inbound[0].json
}

# A forwarded email the worker could not handle, five times.
resource "aws_cloudwatch_metric_alarm" "inbound_dead" {
  count               = local.inbound_on ? 1 : 0
  alarm_name          = "${local.name}-inbound-dead-letters"
  alarm_description   = "A forwarded email could not be handled and is in ${aws_sqs_queue.inbound_dead[0].name}; the message is deleted from the bucket after a day. See the worker's log group."
  namespace           = "AWS/SQS"
  metric_name         = "ApproximateNumberOfMessagesVisible"
  dimensions          = { QueueName = aws_sqs_queue.inbound_dead[0].name }
  statistic           = "Maximum"
  period              = 300
  evaluation_periods  = 1
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}
