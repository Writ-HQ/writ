#!/usr/bin/env bash
# Tests deploy-changes.sh against a stand-in `gh` and a throwaway git
# repository: no network, no GitHub. Run by make infra-check.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/deploy-changes.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# main: A (both), B (api/), C (web/), D (docs only). X is on another
# branch.
git init -q -b main "$work/repo"
cd "$work/repo"
git config user.email test@example.ca
git config user.name Test
mkdir -p api web docs .github/workflows
echo 1 > api/a && echo 1 > web/w && echo 1 > .github/workflows/deploy-staging.yml
git add -A && git commit -q -m A && A=$(git rev-parse HEAD)
echo 2 > api/a && git commit -qam B && B=$(git rev-parse HEAD)
echo 2 > web/w && git commit -qam C && C=$(git rev-parse HEAD)
echo 1 > docs/d && git add -A && git commit -q -m D && D=$(git rev-parse HEAD)
git checkout -q -b other "$A"
echo 3 > web/w && git commit -qam X && X=$(git rev-parse HEAD)
git checkout -q main

# The stand-in gh answers from $work/api/<path>, with ? & = / as _.
mkdir -p "$work/bin" "$work/api"
cat > "$work/bin/gh" <<'EOF'
#!/usr/bin/env bash
[ "$1" = api ] || exit 2
file="$FAKE_API/$(echo "$2" | tr '?&=/' '____')"
if [ -f "$file" ]; then jq -r "$4" "$file"; else echo '[]' | jq -r "$4"; fi
EOF
chmod +x "$work/bin/gh"
export PATH="$work/bin:$PATH" FAKE_API="$work/api" GITHUB_REPOSITORY=Example-Org/example

api() { echo "$2" > "$work/api/$(echo "$1" | tr '?&=/' '____')"; }
p=repos/Example-Org/example
deployments() { # environment, then "id:sha" pairs, newest first
  local env=$1 json="" id sha
  shift
  for pair in "$@"; do
    id=${pair%%:*} sha=${pair#*:}
    json="$json${json:+,}{\"id\":$id,\"sha\":\"$sha\"}"
  done
  api "$p/deployments?environment=$env&per_page=30" "[$json]"
}
state() { api "$p/deployments/$1/statuses?per_page=1" "[{\"state\":\"$2\"}]"; }

failures=0
run() { # name, commit, expected api, expected web
  local name=$1
  export GITHUB_SHA=$2 GITHUB_OUTPUT="$work/output"
  : > "$GITHUB_OUTPUT"
  if ! bash "$script" > "$work/log" 2>&1; then
    echo "FAIL $name: the script failed"
    sed 's/^/  /' "$work/log"
    failures=$((failures + 1))
    return
  fi
  got_api=$(sed -n 's/^api=//p' "$GITHUB_OUTPUT")
  got_web=$(sed -n 's/^web=//p' "$GITHUB_OUTPUT")
  if [ "$got_api" != "$3" ] || [ "$got_web" != "$4" ]; then
    echo "FAIL $name: api=$got_api (want $3), web=$got_web (want $4)"
    sed 's/^/  /' "$work/log"
    failures=$((failures + 1))
  else
    echo "ok   $name"
  fi
}

run "no deploys yet: both" "$D" true true

# Both last went out at A.
deployments staging-api 1:"$A"
deployments staging-web 2:"$A"
state 1 success
state 2 success
run "each part changed since A: both" "$D" true true
run "only api/ changed since A" "$B" true false

# The API went out at B; the web app's deploys at B and C failed. The
# web app still ships C's change, as the push's own diff (C..D) would not.
deployments staging-api 3:"$B" 1:"$A"
deployments staging-web 5:"$C" 4:"$B" 2:"$A"
state 3 success
state 4 failure
state 5 failure
run "a failed web deploy is not left behind" "$D" false true

# A deploy still running does not count; the last success does.
state 5 in_progress
run "a running deploy is not a deploy" "$D" false true

# Once C's web deploy succeeds, D (docs only) ships nothing.
state 5 success
run "nothing changed since each part last went out" "$D" false false

# A successful deploy of a commit not on main's history is ignored.
deployments staging-web 6:"$X" 5:"$C" 4:"$B" 2:"$A"
state 6 success
run "a deploy from another branch is ignored" "$D" false false

# The workflow counts for both.
echo 2 > .github/workflows/deploy-staging.yml
git commit -qam E
run "the workflow changed: both" "$(git rev-parse HEAD)" true true

[ "$failures" = 0 ] || exit 1
