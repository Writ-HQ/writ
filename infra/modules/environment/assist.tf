# The AI assistants (decision 0094). Off unless assist_enabled. With it,
# the API and the worker get ASSIST_MODEL=bedrock, and the worker, the
# only one that calls the model, may invoke Claude through Bedrock's
# Canada inference profiles: they send each request to ca-central-1 or
# ca-west-1 (Calgary) and nowhere else. The API only offers the switches.
#
# Before turning it on, a person sets Bedrock's data retention for the
# account to none and enables the models (docs/before-launch.md).

locals {
  # Bedrock's Canada inference profiles, and the regions they route to.
  assist_profiles = ["ca.anthropic.claude-haiku-5-5", "ca.anthropic.claude-sonnet-5-5"]
  assist_regions  = ["ca-central-1", "ca-west-1"]
  assist_environment = var.assist_enabled ? {
    ASSIST_MODEL          = "bedrock"
    ASSIST_MONTHLY_TOKENS = tostring(var.assist_monthly_tokens)
  } : {}
}

data "aws_iam_policy_document" "worker_assist" {
  count = var.assist_enabled && var.worker_enabled ? 1 : 0

  # Calling the model goes through a profile...
  statement {
    sid       = "InvokeCanadaProfiles"
    actions   = ["bedrock:InvokeModel", "bedrock:InvokeModelWithResponseStream"]
    resources = [for p in local.assist_profiles : "arn:aws:bedrock:${local.region}:${local.account_id}:inference-profile/${p}"]
  }
  # ...which needs the model in each region it routes to, and only
  # through those profiles.
  statement {
    sid     = "InvokeModelsThroughProfiles"
    actions = ["bedrock:InvokeModel", "bedrock:InvokeModelWithResponseStream"]
    resources = flatten([for r in local.assist_regions : [
      for p in local.assist_profiles : "arn:aws:bedrock:${r}::foundation-model/${trimprefix(p, "ca.")}*"
    ]])
    condition {
      test     = "StringLike"
      variable = "bedrock:InferenceProfileArn"
      values   = [for p in local.assist_profiles : "arn:aws:bedrock:${local.region}:${local.account_id}:inference-profile/${p}"]
    }
  }
}

resource "aws_iam_role_policy" "worker_assist" {
  count = var.assist_enabled && var.worker_enabled ? 1 : 0

  name   = "assist-bedrock"
  role   = module.worker[0].task_role_name
  policy = data.aws_iam_policy_document.worker_assist[0].json
}
