#!/usr/bin/env bash
# Chooses the commit a production release ships (decision 0085), and
# refuses one that staging has not run.
#
#   release-commit.sh [<sha>]
#
# With a full SHA: it must be on origin/main and have a successful deploy
# to staging (staging-api or staging-web in GitHub's Deployments). Without
# one: the newest commit with such a deploy. Writes sha=<sha> to
# GITHUB_OUTPUT and a line to the job summary.
set -euo pipefail

repo="$GITHUB_REPOSITORY"
wanted="${1:-}"
environments="staging-api staging-web"

# The newest status of a deployment: success, failure, in_progress...
state_of() {
  gh api "repos/$repo/deployments/$1/statuses?per_page=1" --jq '.[0].state // ""'
}

# Successful staging deploys as "<created_at> <sha>" lines, newest first.
# $1 is an extra query, such as &sha=<sha>.
successful() {
  for env in $environments; do
    gh api "repos/$repo/deployments?environment=$env&per_page=30$1" \
      --jq '.[] | "\(.id) \(.created_at) \(.sha)"' |
      while read -r id created sha; do
        if [ "$(state_of "$id")" = success ]; then
          echo "$created $sha"
        fi
      done
  done | sort -r
}

if [ -z "$wanted" ]; then
  sha=$(successful "" | head -n 1 | cut -d' ' -f2)
  if [ -z "$sha" ]; then
    echo "::error::Staging has no successful deploy to release."
    exit 1
  fi
else
  if ! [[ "$wanted" =~ ^[0-9a-f]{40}$ ]]; then
    echo "::error::Give the commit's full 40-character SHA, or leave it empty."
    exit 1
  fi
  sha="$wanted"
  if [ -z "$(successful "&sha=$sha" | head -n 1)" ]; then
    echo "::error::$sha has no successful deploy to staging. Release only what staging has run."
    exit 1
  fi
fi

git fetch --quiet origin main
if ! git merge-base --is-ancestor "$sha" origin/main; then
  echo "::error::$sha is not on main."
  exit 1
fi

echo "Releasing $sha"
echo "sha=$sha" >> "$GITHUB_OUTPUT"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  echo "Releasing \`$sha\`: $(git log -1 --format=%s "$sha")" >> "$GITHUB_STEP_SUMMARY"
fi
