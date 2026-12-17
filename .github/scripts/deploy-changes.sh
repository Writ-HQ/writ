#!/usr/bin/env bash
# Decides what a staging deploy ships: the API, the web app, or both.
#
#   deploy-changes.sh
#
# Each part is compared with the commit staging last deployed it from
# successfully (staging-api or staging-web in GitHub's Deployments), not
# with the push's previous commit. A deploy that failed, or that skipped
# a part, then leaves nothing behind: the next one ships every change
# since that part last went out. A part changed since then (api/ or
# web/, or this workflow, which counts for both) is shipped; so is one
# with no successful deploy on this commit's history.
#
# Needs GITHUB_REPOSITORY, GITHUB_SHA, GITHUB_OUTPUT, gh signed in (GH_TOKEN)
# and the whole history checked out. Writes api=true|false and
# web=true|false to GITHUB_OUTPUT.
set -euo pipefail

repo="$GITHUB_REPOSITORY"
head="$GITHUB_SHA"
workflow=.github/workflows/deploy-staging.yml

# The newest status of a deployment: success, failure, in_progress...
state_of() {
  gh api "repos/$repo/deployments/$1/statuses?per_page=1" --jq '.[0].state // ""'
}

# The commit of the newest successful deploy of an environment that is in
# this commit's history, or nothing.
last_deployed() {
  gh api "repos/$repo/deployments?environment=$1&per_page=30" \
    --jq '.[] | "\(.id) \(.sha)"' |
    while read -r id sha; do
      if git merge-base --is-ancestor "$sha" "$head" 2>/dev/null && [ "$(state_of "$id")" = success ]; then
        echo "$sha"
        break
      fi
    done
}

decide() { # name, environment, folder
  local name=$1 env=$2 folder=$3 base
  base=$(last_deployed "$env")
  if [ -z "$base" ]; then
    echo "$name: no successful deploy to $env in this commit's history: deploying."
    echo "$name=true" >> "$GITHUB_OUTPUT"
    return
  fi
  if git diff --quiet "$base" "$head" -- "$folder" "$workflow"; then
    echo "$name: unchanged since ${base:0:7}, last deployed to $env."
    echo "$name=false" >> "$GITHUB_OUTPUT"
  else
    echo "$name: changed since ${base:0:7}, last deployed to $env: deploying."
    echo "$name=true" >> "$GITHUB_OUTPUT"
  fi
}

decide api staging-api api/
decide web staging-web web/
