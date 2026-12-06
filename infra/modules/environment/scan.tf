# The malware scan for documents on cases (decision 0036). Amazon
# GuardDuty Malware Protection for S3 scans each new object under
# tenants/ in the files bucket and sends its result to EventBridge; a rule
# here sends the results for this bucket to an SQS queue, and the worker
# reads them (package files/scan) and records each document's status. A
# document opens only once it is clean, and an infected one is deleted at
# once.
#
# GuardDuty also tags each object it scanned (GuardDutyMalwareScanStatus).
# The bucket policy uses the tag as a second lock: no one but GuardDuty may
# read a document that is not tagged clean, so a link the API signs by
# mistake does not open it either.
#
# The results carry a bucket and a key (ids only), never the file. The
# queue is encrypted with SQS's own keys; a message that fails three times
# goes to the dead-letter queue, and the alarm says so.

locals {
  scan_role_name = "${local.name}-malware-scan"
  # Given to the worker.
  scan_environment = {
    SCAN_RESULTS_QUEUE_URL = aws_sqs_queue.scan_results.url
  }
  # Every document; the other files are scanned too, and their results
  # dropped by the worker.
  documents_objects = "${aws_s3_bucket.files.arn}/tenants/*/cases/*"
}

data "aws_iam_policy_document" "scan_trust" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["malware-protection-plan.guardduty.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account_id]
    }
  }
}

resource "aws_iam_role" "scan" {
  name               = local.scan_role_name
  assume_role_policy = data.aws_iam_policy_document.scan_trust.json
}

# The permissions GuardDuty's documentation lists for a protected bucket
# encrypted with SSE-S3 ("Create or update IAM role policy").
data "aws_iam_policy_document" "scan" {
  statement {
    sid = "AllowManagedRuleToSendS3EventsToGuardDuty"
    actions = [
      "events:PutRule", "events:DeleteRule", "events:PutTargets", "events:RemoveTargets",
    ]
    resources = ["arn:aws:events:${local.region}:${local.account_id}:rule/DO-NOT-DELETE-AmazonGuardDutyMalwareProtectionS3*"]
    condition {
      test     = "StringLike"
      variable = "events:ManagedBy"
      values   = ["malware-protection-plan.guardduty.amazonaws.com"]
    }
  }

  statement {
    sid       = "AllowGuardDutyToMonitorEventBridgeManagedRule"
    actions   = ["events:DescribeRule", "events:ListTargetsByRule"]
    resources = ["arn:aws:events:${local.region}:${local.account_id}:rule/DO-NOT-DELETE-AmazonGuardDutyMalwareProtectionS3*"]
  }

  statement {
    sid = "AllowPostScanTag"
    actions = [
      "s3:PutObjectTagging", "s3:GetObjectTagging", "s3:PutObjectVersionTagging", "s3:GetObjectVersionTagging",
    ]
    resources = ["${aws_s3_bucket.files.arn}/*"]
  }

  statement {
    sid       = "AllowEnableS3EventBridgeEvents"
    actions   = ["s3:PutBucketNotification", "s3:GetBucketNotification"]
    resources = [aws_s3_bucket.files.arn]
  }

  statement {
    sid       = "AllowPutValidationObject"
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.files.arn}/malware-protection-resource-validation-object"]
  }

  statement {
    sid       = "AllowCheckBucketOwnership"
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.files.arn]
  }

  statement {
    sid       = "AllowMalwareScan"
    actions   = ["s3:GetObject", "s3:GetObjectVersion"]
    resources = ["${aws_s3_bucket.files.arn}/*"]
  }
}

resource "aws_iam_role_policy" "scan" {
  name   = "malware-scan"
  role   = aws_iam_role.scan.name
  policy = data.aws_iam_policy_document.scan.json
}

resource "aws_guardduty_malware_protection_plan" "files" {
  role = aws_iam_role.scan.arn

  protected_resource {
    s3_bucket {
      bucket_name     = aws_s3_bucket.files.bucket
      object_prefixes = ["tenants/"]
    }
  }

  actions {
    tagging {
      status = "ENABLED"
    }
  }

  depends_on = [aws_iam_role_policy.scan]
}

resource "aws_sqs_queue" "scan_results_dead" {
  name                      = "${local.name}-scan-results-dead"
  sqs_managed_sse_enabled   = true
  message_retention_seconds = 1209600 # 14 days, the most SQS keeps
}

resource "aws_sqs_queue" "scan_results" {
  name                       = "${local.name}-scan-results"
  sqs_managed_sse_enabled    = true
  message_retention_seconds  = 345600 # 4 days
  visibility_timeout_seconds = 60
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.scan_results_dead.arn
    maxReceiveCount     = 3
  })
}

resource "aws_cloudwatch_event_rule" "scan_results" {
  name        = "${local.name}-scan-results"
  description = "GuardDuty's malware scan results for ${aws_s3_bucket.files.bucket}, to the worker's queue (decision 0036)."
  event_pattern = jsonencode({
    source      = ["aws.guardduty"]
    detail-type = ["GuardDuty Malware Protection Object Scan Result"]
    detail = {
      s3ObjectDetails = { bucketName = [aws_s3_bucket.files.bucket] }
    }
  })
}

resource "aws_cloudwatch_event_target" "scan_results" {
  rule = aws_cloudwatch_event_rule.scan_results.name
  arn  = aws_sqs_queue.scan_results.arn
}

# Only that rule may send to the queue.
data "aws_iam_policy_document" "scan_results_queue" {
  statement {
    sid       = "ScanResultsRule"
    actions   = ["sqs:SendMessage"]
    resources = [aws_sqs_queue.scan_results.arn]
    principals {
      type        = "Service"
      identifiers = ["events.amazonaws.com"]
    }
    condition {
      test     = "ArnEquals"
      variable = "aws:SourceArn"
      values   = [aws_cloudwatch_event_rule.scan_results.arn]
    }
  }
}

resource "aws_sqs_queue_policy" "scan_results" {
  queue_url = aws_sqs_queue.scan_results.id
  policy    = data.aws_iam_policy_document.scan_results_queue.json
}

# The worker reads and deletes the results.
data "aws_iam_policy_document" "worker_scan" {
  count = var.worker_enabled ? 1 : 0

  statement {
    sid       = "ReadScanResults"
    actions   = ["sqs:ReceiveMessage", "sqs:DeleteMessage"]
    resources = [aws_sqs_queue.scan_results.arn]
  }
}

resource "aws_iam_role_policy" "worker_scan" {
  count = var.worker_enabled ? 1 : 0

  name   = "scan-results"
  role   = module.worker[0].task_role_name
  policy = data.aws_iam_policy_document.worker_scan[0].json
}

# A result the worker could not record, three times.
resource "aws_cloudwatch_metric_alarm" "scan_results_dead" {
  alarm_name          = "${local.name}-scan-results-dead-letters"
  alarm_description   = "A malware scan result could not be recorded and is in ${aws_sqs_queue.scan_results_dead.name}: its document stays closed. See the worker's log group for the key."
  namespace           = "AWS/SQS"
  metric_name         = "ApproximateNumberOfMessagesVisible"
  dimensions          = { QueueName = aws_sqs_queue.scan_results_dead.name }
  statistic           = "Maximum"
  period              = 300
  evaluation_periods  = 1
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}
