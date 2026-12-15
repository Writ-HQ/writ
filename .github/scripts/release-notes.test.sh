#!/usr/bin/env bash
# Tests release-notes.sh against a throwaway git repository: no network,
# no GitHub. Run by make infra-check.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/release-notes.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

git init -q -b main "$work/repo"
cd "$work/repo"
git config user.email test@example.ca
git config user.name Test
export GITHUB_REPOSITORY=Example-Org/example

# Merges a branch with one commit into main as GitHub does.
merge() { # number, branch, title
  git checkout -q -b "$2"
  git commit -q --allow-empty -m "$3"
  git checkout -q main
  git merge -q --no-ff "$2" -m "Merge pull request #$1 from Example-Org/$2" -m "$3"
}

git commit -q --allow-empty -m "Start" && first=$(git rev-parse HEAD)

failures=0
fail() {
  echo "FAIL $1"
  sed 's/^/  /' "$work/notes" 2>/dev/null || true
  failures=$((failures + 1))
}
run() { # date, sha; leaves the tag in $tag and the notes in $work/notes
  export GITHUB_OUTPUT="$work/output" RELEASE_DATE="$1"
  : > "$GITHUB_OUTPUT"
  rm -f "$work/notes"
  bash "$script" "$2" "$work/notes" > "$work/log" 2>&1 || {
    echo "FAIL the script failed for $2"
    sed 's/^/  /' "$work/log"
    exit 1
  }
  tag=$(sed -n 's/^tag=//p' "$GITHUB_OUTPUT")
}
has() { grep -qF -- "$1" "$work/notes"; }

# The first release: no list, a link to the history.
run 2026.12.01 "$first"
if [ "$tag" = v2026.12.01 ] && has "The first production release" && ! has "## Changes"; then
  echo "ok   the first release"
else fail "the first release (tag '$tag')"; fi
git tag "$tag" "$first"

# Pull requests, a dependency update with an @ in its title, and a commit
# made on main directly.
merge 5 add-maps "Add the riding map"
merge 6 dependabot/npm_and_yarn/web/types/node-25.1.0 "Bump @types/node from 25.0.0 to 25.1.0 in /web"
git commit -q --allow-empty -m "Fix a typo in the runbook"
merge 7 fix-tour "Tour: thank @everyone, mail me at help@example.ca"
second=$(git rev-parse HEAD)

SUMMARY="Maps and a calmer tour." run 2026.12.01 "$second"
if [ "$tag" = v2026.12.01.2 ]; then echo "ok   a second release the same day"; else fail "second same-day tag '$tag'"; fi
if [ "$(head -n 1 "$work/notes")" = "Maps and a calmer tour." ]; then echo "ok   the summary comes first"; else fail "the summary"; fi
if has "## Changes" && has "- Add the riding map (#5)" && has "- Fix a typo in the runbook" \
  && [ "$(grep -c '^- ' "$work/notes")" = 4 ] \
  && [ "$(grep -n 'riding map' "$work/notes" | cut -d: -f1)" -lt "$(grep -n 'Fix a typo' "$work/notes" | cut -d: -f1)" ]; then
  echo "ok   pull requests and direct commits, oldest first"
else fail "the list of changes"; fi
if has "## Dependency updates" && has '- Bump `@types/node` from 25.0.0 to 25.1.0 in /web (#6)' \
  && ! sed -n '/## Changes/,/## Dependency/p' "$work/notes" | grep -q Bump; then
  echo "ok   dependency updates apart"
else fail "dependency updates"; fi
if has '- Tour: thank `@everyone`, mail me at help@example.ca (#7)' && ! grep -E '(^|[^`[:alnum:]])@[[:alnum:]]' "$work/notes" >/dev/null; then
  echo "ok   nobody is mentioned"
else fail "mentions"; fi
if has "https://github.com/Example-Org/example/compare/v2026.12.01...$second"; then
  echo "ok   a link to everything since the previous release"
else fail "the compare link"; fi
git tag "$tag" "$second"

# The same commit again (the runbook releases it twice): nothing.
run 2026.12.02 "$second"
if [ -z "$tag" ] && [ ! -e "$work/notes" ]; then echo "ok   the same commit again publishes nothing"; else fail "same commit (tag '$tag')"; fi

# Back to an earlier commit.
run 2026.12.03 "$first"
if [ "$tag" = v2026.12.03 ] && has "Returns production to an earlier commit than v2026.12.01.2" && ! has "## Changes"; then
  echo "ok   a rollback"
else fail "a rollback (tag '$tag')"; fi

[ "$failures" = 0 ] || exit 1
