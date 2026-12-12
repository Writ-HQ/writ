# The map's basemap (decision 0075): one PMTiles file of OpenStreetMap
# vector tiles, cut to Canada, that the API reads a range at a time and
# serves as public tiles. It holds no workspace's data, but the bucket is
# private like every other: only the API's role reads it, over TLS. A
# person uploads the file (runbooks/geodata.md); Terraform never does.
#
# Off unless map_tiles_enabled: without it the map draws people and
# ridings on a blank background.

locals {
  map_tiles_bucket = "${local.name}-map-tiles-${local.account_id}"
  map_tiles_key    = "basemap.pmtiles"

  map_tiles_environment = var.map_tiles_enabled ? {
    MAP_TILES_BUCKET = aws_s3_bucket.map_tiles[0].bucket
    MAP_TILES_KEY    = local.map_tiles_key
    MAP_TILES_REGION = local.region
  } : {}
}

resource "aws_s3_bucket" "map_tiles" {
  count  = var.map_tiles_enabled ? 1 : 0
  bucket = local.map_tiles_bucket
}

resource "aws_s3_bucket_public_access_block" "map_tiles" {
  count  = var.map_tiles_enabled ? 1 : 0
  bucket = aws_s3_bucket.map_tiles[0].id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "map_tiles" {
  count  = var.map_tiles_enabled ? 1 : 0
  bucket = aws_s3_bucket.map_tiles[0].id

  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "map_tiles" {
  count  = var.map_tiles_enabled ? 1 : 0
  bucket = aws_s3_bucket.map_tiles[0].id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# Uploads of a 10 GB file are multipart; one never finished is dropped.
resource "aws_s3_bucket_lifecycle_configuration" "map_tiles" {
  count  = var.map_tiles_enabled ? 1 : 0
  bucket = aws_s3_bucket.map_tiles[0].id

  rule {
    id     = "unfinished-uploads"
    status = "Enabled"
    filter {}
    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }
}

data "aws_iam_policy_document" "map_tiles_bucket" {
  count = var.map_tiles_enabled ? 1 : 0

  statement {
    sid       = "OnlyTLS"
    effect    = "Deny"
    actions   = ["s3:*"]
    resources = [aws_s3_bucket.map_tiles[0].arn, "${aws_s3_bucket.map_tiles[0].arn}/*"]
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

resource "aws_s3_bucket_policy" "map_tiles" {
  count  = var.map_tiles_enabled ? 1 : 0
  bucket = aws_s3_bucket.map_tiles[0].id
  policy = data.aws_iam_policy_document.map_tiles_bucket[0].json

  depends_on = [aws_s3_bucket_public_access_block.map_tiles]
}

# The API reads the one file, nothing else.
data "aws_iam_policy_document" "map_tiles_access" {
  count = var.map_tiles_enabled ? 1 : 0

  statement {
    sid       = "ReadBasemap"
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.map_tiles[0].arn}/${local.map_tiles_key}"]
  }
}

resource "aws_iam_role_policy" "map_tiles_access" {
  count  = var.map_tiles_enabled ? 1 : 0
  name   = "map-tiles"
  role   = module.api.task_role_name
  policy = data.aws_iam_policy_document.map_tiles_access[0].json
}
