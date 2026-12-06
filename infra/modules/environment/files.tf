# Import and export files (decision 0032), pictures for posts (decision
# 0034) and documents on cases (decision 0036, scanned as scan.tf says):
# one private bucket in the environment's region. Every file is
# under tenants/<tenant id>/, named by its row, which records the key. The
# API writes uploads and reads them to check; the worker reads uploads to
# commit and writes exports; the API signs five-minute download links to
# exports and pictures; the worker signs half-hour links Meta fetches a
# post's pictures from; the purge deletes.
#
# Nothing here is public: public access is blocked, only TLS is allowed,
# objects are encrypted (SSE-S3), and the bucket keeps no versions, so a
# deleted file is gone. The application deletes each file when its row
# lets go of it; the lifecycle rules are the backstop if that fails.

locals {
  files_bucket = "${local.name}-files-${local.account_id}"

  # Given to the API, the worker and the purge.
  files_environment = {
    FILES_BUCKET = aws_s3_bucket.files.bucket
    FILES_REGION = local.region
  }
  files_objects = "${aws_s3_bucket.files.arn}/tenants/*"
}

resource "aws_s3_bucket" "files" {
  bucket = local.files_bucket
}

resource "aws_s3_bucket_public_access_block" "files" {
  bucket = aws_s3_bucket.files.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "files" {
  bucket = aws_s3_bucket.files.id

  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "files" {
  bucket = aws_s3_bucket.files.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# The application tags each file with its kind (files.S3.Put). An export
# can be downloaded for a day, an import is cleared by the retention purge
# 30 days after it last changed; each rule waits a little longer. Where
# rules overlap, S3 keeps a file for the shortest.
#
# Pictures (kind=media) have no rule: one is kept while a post has it,
# which can be for years, and S3 cannot see that. The retention purge
# removes a picture, row and file, a day after it was last on a post, and
# with its post when a deleted post is removed. So there is no rule for
# everything else either: S3 has no filter for "untagged", and a rule for
# every file would remove pictures still in use. Writ tags every file in
# the same request that writes it.
resource "aws_s3_bucket_lifecycle_configuration" "files" {
  bucket = aws_s3_bucket.files.id

  rule {
    id     = "exports"
    status = "Enabled"
    filter {
      tag {
        key   = "kind"
        value = "exports"
      }
    }
    expiration {
      days = var.files_export_expiry_days
    }
  }

  rule {
    id     = "imports"
    status = "Enabled"
    filter {
      tag {
        key   = "kind"
        value = "imports"
      }
    }
    expiration {
      days = var.files_import_expiry_days
    }
  }

  # Forwarded email waiting to be filed (decision 0037): the purge
  # removes it after 30 days, or when it is filed or deleted.
  rule {
    id     = "mail"
    status = "Enabled"
    filter {
      tag {
        key   = "kind"
        value = "mail"
      }
    }
    expiration {
      days = 35
    }
  }

  # Every file: uploads never finished. Nothing is removed whole here
  # (see above).
  rule {
    id     = "everything"
    status = "Enabled"
    filter {}
    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

data "aws_iam_policy_document" "files_bucket" {
  statement {
    sid       = "OnlyTLS"
    effect    = "Deny"
    actions   = ["s3:*"]
    resources = [aws_s3_bucket.files.arn, "${aws_s3_bucket.files.arn}/*"]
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

  # Documents on cases open only once GuardDuty has tagged them clean
  # (scan.tf, decision 0036); GuardDuty itself reads them to scan.
  statement {
    sid       = "OnlyScannedDocuments"
    effect    = "Deny"
    actions   = ["s3:GetObject", "s3:GetObjectVersion"]
    resources = [local.documents_objects]
    principals {
      type        = "*"
      identifiers = ["*"]
    }
    condition {
      test     = "StringNotEquals"
      variable = "s3:ExistingObjectTag/GuardDutyMalwareScanStatus"
      values   = ["NO_THREATS_FOUND"]
    }
    condition {
      test     = "ArnNotEquals"
      variable = "aws:PrincipalArn"
      values   = [aws_iam_role.scan.arn]
    }
  }
}

resource "aws_s3_bucket_policy" "files" {
  bucket = aws_s3_bucket.files.id
  policy = data.aws_iam_policy_document.files_bucket.json

  depends_on = [aws_s3_bucket_public_access_block.files]
}

# What each task may do with the files. The API also signs download
# links, which work only while its role may read the file; so does the
# worker, for the links Meta fetches pictures from. Pictures are under
# tenants/* like the rest: the API writes them, the worker reads them, the
# purge deletes them.
locals {
  files_access = {
    api    = ["s3:PutObject", "s3:PutObjectTagging", "s3:GetObject", "s3:DeleteObject"]
    worker = ["s3:PutObject", "s3:PutObjectTagging", "s3:GetObject", "s3:DeleteObject"]
    purge  = ["s3:DeleteObject"]
  }
  files_task_roles = merge(
    { api = module.api.task_role_name, purge = module.purge.task_role_name },
    { for m in module.worker : "worker" => m.task_role_name },
  )
}

data "aws_iam_policy_document" "files_access" {
  for_each = local.files_task_roles

  statement {
    sid       = "TenantFiles"
    actions   = local.files_access[each.key]
    resources = [local.files_objects]
  }

  # The purge lists a tenant's folders to delete them all on erasure.
  dynamic "statement" {
    for_each = each.key == "purge" ? [1] : []
    content {
      sid       = "ListTenantFolders"
      actions   = ["s3:ListBucket"]
      resources = [aws_s3_bucket.files.arn]
      condition {
        test     = "StringLike"
        variable = "s3:prefix"
        values   = ["tenants/*"]
      }
    }
  }
}

resource "aws_iam_role_policy" "files_access" {
  for_each = local.files_task_roles

  name   = "files"
  role   = each.value
  policy = data.aws_iam_policy_document.files_access[each.key].json
}
