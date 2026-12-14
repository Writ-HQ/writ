#!/usr/bin/env bash
# Tests release-commit.sh against a stand-in `gh` and a throwaway git
# repository: no network, no GitHub. Run by make infra-check.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/release-commit.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# A repository whose origin's main has commits A and B, and a commit C on
# another branch.
git init -q --bare "$work/origin.git"
git init -q -b main "$work/repo"
cd "$work/repo"
git config user.email test@example.ca
git config user.name Test
git commit -q --allow-empty -m A && A=$(git rev-parse HEAD)
git commit -q --allow-empty -m B && B=$(git rev-parse HEAD)
git remote add origin "$work/origin.git"
git push -q origin main
git checkout -q -b other
git commit -q --allow-empty -m C && C=$(git rev-parse HEAD)
git checkout -q main

# The stand-in gh answers from $work/api/<path>, with ? and & as _.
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
# staging-api: B failed (newest), A succeeded. staging-web: C succeeded
# (C is not on main), B in progress.
api "$p/deployments?environment=staging-api&per_page=30" "[{\"id\":2,\"created_at\":\"2026-12-02T00:00:00Z\",\"sha\":\"$B\"},{\"id\":1,\"created_at\":\"2026-12-01T00:00:00Z\",\"sha\":\"$A\"}]"
api "$p/deployments?environment=staging-web&per_page=30" "[{\"id\":4,\"created_at\":\"2026-12-03T00:00:00Z\",\"sha\":\"$B\"}]"
api "$p/deployments?environment=staging-api&per_page=30&sha=$A" "[{\"id\":1,\"created_at\":\"2026-12-01T00:00:00Z\",\"sha\":\"$A\"}]"
api "$p/deployments?environment=staging-api&per_page=30&sha=$B" "[{\"id\":2,\"created_at\":\"2026-12-02T00:00:00Z\",\"sha\":\"$B\"}]"
api "$p/deployments?environment=staging-web&per_page=30&sha=$B" "[{\"id\":4,\"created_at\":\"2026-12-03T00:00:00Z\",\"sha\":\"$B\"}]"
api "$p/deployments?environment=staging-web&per_page=30&sha=$C" "[{\"id\":5,\"created_at\":\"2026-12-04T00:00:00Z\",\"sha\":\"$C\"}]"
api "$p/deployments/1/statuses?per_page=1" '[{"state":"success"}]'
api "$p/deployments/2/statuses?per_page=1" '[{"state":"failure"}]'
api "$p/deployments/4/statuses?per_page=1" '[{"state":"in_progress"}]'
api "$p/deployments/5/statuses?per_page=1" '[{"state":"success"}]'

failures=0
run() { # name, expected exit, expected sha or "", args...
  local name=$1 want_code=$2 want_sha=$3
  shift 3
  export GITHUB_OUTPUT="$work/output"
  : > "$GITHUB_OUTPUT"
  set +e
  bash "$script" "$@" > "$work/log" 2>&1
  code=$?
  set -e
  got=$(sed -n 's/^sha=//p' "$GITHUB_OUTPUT")
  if [ "$code" != "$want_code" ] || [ "$got" != "$want_sha" ]; then
    echo "FAIL $name: exit $code (want $want_code), sha '$got' (want '$want_sha')"
    sed 's/^/  /' "$work/log"
    failures=$((failures + 1))
  else
    echo "ok   $name"
  fi
}

run "default is the newest successful staging deploy" 0 "$A"
run "a commit staging ran successfully" 0 "$A" "$A"
run "a commit whose staging deploys failed or are running" 1 "" "$B"
run "a commit not on main, even if staging ran it" 1 "" "$C"
run "a short SHA" 1 "" "${A:0:7}"

# Once B's web deploy succeeds, it is the default.
api "$p/deployments/4/statuses?per_page=1" '[{"state":"success"}]'
run "default follows the newest success" 0 "$B"

[ "$failures" = 0 ] || exit 1
