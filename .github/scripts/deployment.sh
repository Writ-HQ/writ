#!/usr/bin/env bash
# Records a deploy in GitHub's Deployments (the repository page's
# "Deployments" and each commit), through the REST API with the job's own
# token. It never fails the deploy: a recording that fails is a warning.
#
#   deployment.sh start <environment>             prints id=<id> to GITHUB_OUTPUT
#   deployment.sh finish <id> <job status> <url>  success, failure or cancelled
set -uo pipefail

repo="$GITHUB_REPOSITORY"
run_url="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"

case "${1:-}" in
  start)
    id=$(jq -n --arg ref "$GITHUB_SHA" --arg env "$2" \
      '{ref: $ref, environment: $env, auto_merge: false, required_contexts: [], transient_environment: false, production_environment: false}' |
      gh api "repos/$repo/deployments" --input - --jq .id 2>/dev/null) || id=""
    if [ -z "$id" ]; then
      echo "::warning::Could not record the deploy in GitHub."
      exit 0
    fi
    gh api "repos/$repo/deployments/$id/statuses" -f state=in_progress -f log_url="$run_url" >/dev/null 2>&1 || true
    echo "id=$id" >> "$GITHUB_OUTPUT"
    ;;
  finish)
    case "$3" in
      success) state=success ;;
      cancelled) state=inactive ;;
      *) state=failure ;;
    esac
    args=(-f state="$state" -f log_url="$run_url")
    if [ "$state" = success ] && [ -n "${4:-}" ]; then
      args+=(-f environment_url="$4")
    fi
    gh api "repos/$repo/deployments/$2/statuses" "${args[@]}" >/dev/null 2>&1 ||
      echo "::warning::Could not record the deploy's outcome in GitHub."
    ;;
  *)
    echo "usage: $0 start <environment> | finish <id> <status> <url>" >&2
    exit 2
    ;;
esac
