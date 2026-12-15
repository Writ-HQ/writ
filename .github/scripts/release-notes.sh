#!/usr/bin/env bash
# Names and writes the GitHub release that records a production release
# (docs/runbooks/production.md, "Releases on GitHub").
#
#   release-notes.sh <sha> <notes-file>
#
# The tag is v<year>.<month>.<day> on Toronto's clock, with .2, .3 ... for
# later releases the same day. The notes are SUMMARY (the workflow's
# input) when given, then what changed since the previous release: the
# titles of the pull requests merged in between, with dependency updates
# apart. A title's @name is put in code, so the notes mention nobody.
#
# Releasing the commit the newest release already records (the runbook
# does, so the worker and the purge carry the image) publishes nothing:
# it writes no tag. Otherwise it writes tag=<tag> to GITHUB_OUTPUT.
set -euo pipefail

sha=$(git rev-parse "$1^{commit}")
notes="$2"
repo="$GITHUB_REPOSITORY"
day="${RELEASE_DATE:-$(TZ=America/Toronto date +%Y.%m.%d)}"
short=$(git rev-parse --short=7 "$sha")

previous=$(git tag --list 'v[0-9]*' --sort=-v:refname | head -n 1)
if [ -n "$previous" ] && [ "$(git rev-parse "$previous^{commit}")" = "$sha" ]; then
  echo "$previous already records $short: nothing to publish."
  exit 0
fi

tag="v$day"
n=1
while git rev-parse -q --verify "refs/tags/$tag" >/dev/null; do
  n=$((n + 1))
  tag="v$day.$n"
done

# `@name` instead of @name: GitHub notifies whoever a release mentions.
unmention() {
  sed -E 's#(^|[^`[:alnum:]])@([[:alnum:]][[:alnum:]_./-]*)#\1`@\2`#g'
}

# The pull requests merged into main between two commits, oldest first,
# as "- Title (#N)" lines: dependency updates to $2, the rest to $1.
# Commits made on main directly are listed by their subject.
list_changes() {
  local changes="$1" updates="$2" record subject body title number branch
  git log --first-parent --reverse --format='%s%x1f%b%x1e' "$previous..$sha" |
    while IFS= read -r -d $'\x1e' record; do
      record="${record#$'\n'}"
      subject="${record%%$'\x1f'*}"
      body="${record#*$'\x1f'}"
      if [[ "$subject" =~ ^Merge\ pull\ request\ \#([0-9]+)\ from\ ([^ ]+)$ ]]; then
        number="${BASH_REMATCH[1]}"
        branch="${BASH_REMATCH[2]}"
        title=$(printf '%s\n' "$body" | sed '/^[[:space:]]*$/d' | head -n 1)
        title="${title:-$branch}"
        if [[ "$branch" == */dependabot/* || "$branch" == dependabot/* ]]; then
          printf -- '- %s (#%s)\n' "$title" "$number" >> "$updates"
        else
          printf -- '- %s (#%s)\n' "$title" "$number" >> "$changes"
        fi
      elif [[ "$subject" != Merge\ * ]]; then
        printf -- '- %s\n' "$subject" >> "$changes"
      fi
    done
}

{
  if [ -n "${SUMMARY:-}" ]; then
    printf '%s\n\n' "$SUMMARY"
  fi
  echo "Released to production: commit [\`$short\`](https://github.com/$repo/commit/$sha)."
  echo
  if [ -z "$previous" ]; then
    echo "The first production release: [everything up to this commit](https://github.com/$repo/commits/$sha)."
  elif git merge-base --is-ancestor "$sha" "$previous"; then
    echo "Returns production to an earlier commit than $previous."
  else
    changes=$(mktemp)
    updates=$(mktemp)
    list_changes "$changes" "$updates"
    if [ -s "$changes" ]; then
      echo "## Changes"
      echo
      unmention < "$changes"
      echo
    fi
    if [ -s "$updates" ]; then
      echo "## Dependency updates"
      echo
      unmention < "$updates"
      echo
    fi
    rm -f "$changes" "$updates"
    echo "Everything since $previous: https://github.com/$repo/compare/$previous...$sha"
  fi
} > "$notes"

echo "Publishing $tag for $short"
echo "tag=$tag" >> "$GITHUB_OUTPUT"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  echo "GitHub release: \`$tag\`" >> "$GITHUB_STEP_SUMMARY"
fi
