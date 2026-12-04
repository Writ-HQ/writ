# Load balancer access logs (issue #80): one line per request, written by
# Elastic Load Balancing every five minutes to a private bucket in the
# environment's region.
#
# The logs are personal data. Every line carries the client's IP address,
# and the full request URL, query string included: unsubscribe tokens and,
# when Meta first verifies the webhook, hub.verify_token. They are kept
# for alb_access_logs_retention_days (90 by default) and then deleted;
# nobody is given read access by Terraform. Read them with an
# administrator role only, to investigate an incident.
#
# Like the files bucket: public access blocked, objects owned by the
# bucket (no ACLs), only TLS. ELB access logs support only SSE-S3
# (Amazon S3-managed keys), not KMS, so that is what the bucket uses. No
# versions: an expired log is gone.

locals {
  alb_logs_bucket = "${local.name}-alb-logs-${local.account_id}"
  # The prefix ELB writes under; it may not contain "AWSLogs".
  alb_logs_prefix = "alb"
}

resource "aws_s3_bucket" "alb_logs" {
  bucket = local.alb_logs_bucket
}

resource "aws_s3_bucket_public_access_block" "alb_logs" {
  bucket = aws_s3_bucket.alb_logs.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "alb_logs" {
  bucket = aws_s3_bucket.alb_logs.id

  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "alb_logs" {
  bucket = aws_s3_bucket.alb_logs.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "alb_logs" {
  bucket = aws_s3_bucket.alb_logs.id

  rule {
    id     = "expire"
    status = "Enabled"
    filter {}
    expiration {
      days = var.alb_access_logs_retention_days
    }
    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

# Who may write: the ELB log delivery service, only under this account's
# folder and only for load balancers in this account and region. This is
# the policy AWS documents for every region, ca-central-1 included; the
# older policy naming the region's ELB account (985666609251 for
# ca-central-1) still works but AWS recommends replacing it. The
# condition names every load balancer in the account rather than this
# one, because the load balancer needs the policy before it exists.
data "aws_iam_policy_document" "alb_logs" {
  statement {
    sid       = "ELBLogDelivery"
    effect    = "Allow"
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.alb_logs.arn}/${local.alb_logs_prefix}/AWSLogs/${local.account_id}/*"]
    principals {
      type        = "Service"
      identifiers = ["logdelivery.elasticloadbalancing.amazonaws.com"]
    }
    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = ["arn:aws:elasticloadbalancing:${local.region}:${local.account_id}:loadbalancer/*"]
    }
  }

  statement {
    sid       = "OnlyTLS"
    effect    = "Deny"
    actions   = ["s3:*"]
    resources = [aws_s3_bucket.alb_logs.arn, "${aws_s3_bucket.alb_logs.arn}/*"]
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

resource "aws_s3_bucket_policy" "alb_logs" {
  bucket = aws_s3_bucket.alb_logs.id
  policy = data.aws_iam_policy_document.alb_logs.json

  depends_on = [aws_s3_bucket_public_access_block.alb_logs]
}
