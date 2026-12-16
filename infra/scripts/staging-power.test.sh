#!/usr/bin/env bash
# Tests staging-power.sh against a stand-in `aws` that records each call
# and answers from fixed state. Never touches AWS. Run by make infra-check.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/bin"

# The stand-in: logs "<service> <command> <names>" and answers what the
# script reads. DB_STATE and the services' counts come from files.
cat >"$work/bin/aws" <<'EOF'
#!/usr/bin/env bash
state="$STATE_DIR"
args=("$@")
# Drop --region X.
if [ "${args[0]}" = "--region" ]; then args=("${args[@]:2}"); fi
svc=${args[0]} cmd=${args[1]}
arg() { local i; for ((i = 0; i < ${#args[@]}; i++)); do [ "${args[$i]}" = "$1" ] && { echo "${args[$((i + 1))]}"; return; }; done; }
query=$(arg --query)
case "$svc $cmd" in
  "ecs describe-services")
    s=$(arg --services)
    case "$query" in
      *status*) [ -f "$state/svc-$s" ] && echo ACTIVE || echo None ;;
      *serviceArn*) echo "arn:aws:ecs:ca-central-1:1:service/c/$s" ;;
      *desiredCount*runningCount*) echo "$(cat "$state/svc-$s") $(cat "$state/svc-$s")" ;;
      *desiredCount*) cat "$state/svc-$s" ;;
    esac ;;
  "ecs update-service")
    echo "ecs update-service $(arg --service) $(arg --desired-count)" >>"$state/log"
    echo "$(arg --desired-count)" >"$state/svc-$(arg --service)" ;;
  "ecs tag-resource")
    s=${args[3]##*/}; v=$(arg --tags); echo "ecs tag $s ${v##*value=}" >>"$state/log"
    echo "${v##*value=}" >"$state/tag-$s" ;;
  "ecs list-tags-for-resource")
    s=$(arg --resource-arn); s=${s##*/}; cat "$state/tag-$s" 2>/dev/null || echo None ;;
  "rds describe-db-instances")
    db=$(arg --db-instance-identifier); [ -f "$state/db-$db" ] && cat "$state/db-$db" || exit 254 ;;
  "rds stop-db-instance")
    db=$(arg --db-instance-identifier); echo "rds stop $db" >>"$state/log"; echo stopped >"$state/db-$db" ;;
  "rds start-db-instance")
    db=$(arg --db-instance-identifier); echo "rds start $db" >>"$state/log"; echo available >"$state/db-$db" ;;
  "rds wait")
    db=$(arg --db-instance-identifier); echo "rds wait ${args[2]} $db" >>"$state/log"
    [ "${args[2]}" = db-instance-stopped ] && echo stopped >"$state/db-$db"; true ;;
  "scheduler get-schedule")
    echo '{"Name":"writ-staging-purge-retention","GroupName":"writ-staging","ScheduleExpression":"cron(30 3 * * ? *)","State":"ENABLED","FlexibleTimeWindow":{"Mode":"OFF"},"Target":{"Arn":"x","RoleArn":"y"},"Arn":"ignored","CreationDate":"ignored"}' ;;
  "scheduler update-schedule")
    f=$(arg --cli-input-json); f=${f#file://}
    echo "scheduler $(jq -r '.State' "$f") $(jq -r 'has("Arn") or has("CreationDate")' "$f")" >>"$state/log" ;;
  "cloudwatch describe-alarms")
    printf 'writ-staging-api-no-healthy-targets\twrit-staging-db-cpu\n' ;;
  "cloudwatch disable-alarm-actions" | "cloudwatch enable-alarm-actions")
    echo "cloudwatch $cmd ${args[*]:3}" >>"$state/log" ;;
  *) echo "unexpected: $*" >&2; exit 1 ;;
esac
EOF
chmod +x "$work/bin/aws"

export STATE_DIR="$work/state" PATH="$work/bin:$PATH" TMPDIR="$work"
fail=0
check() { # name, expected log
  if [ "$(cat "$STATE_DIR/log")" != "$2" ]; then
    echo "FAIL: $1"; echo "--- expected"; echo "$2"; echo "--- got"; cat "$STATE_DIR/log"; fail=1
  else
    echo "ok: $1"
  fi
}
reset() {
  rm -rf "$STATE_DIR"; mkdir -p "$STATE_DIR"; : >"$STATE_DIR/log"
  echo available >"$STATE_DIR/db-writ-staging"; echo available >"$STATE_DIR/db-writ-staging-zitadel"
  for s in api worker web zitadel; do echo 1 >"$STATE_DIR/svc-writ-staging-$s"; done
  echo 2 >"$STATE_DIR/svc-writ-staging-api"
}

reset
"$here/staging-power.sh" off >/dev/null
check "off holds alarms, disables the purge, stops services then databases, and remembers task counts" \
"cloudwatch disable-alarm-actions writ-staging-api-no-healthy-targets writ-staging-db-cpu
scheduler DISABLED false
ecs tag writ-staging-api 2
ecs update-service writ-staging-api 0
ecs tag writ-staging-worker 1
ecs update-service writ-staging-worker 0
ecs tag writ-staging-web 1
ecs update-service writ-staging-web 0
ecs tag writ-staging-zitadel 1
ecs update-service writ-staging-zitadel 0
rds stop writ-staging
rds stop writ-staging-zitadel"

: >"$STATE_DIR/log"
"$here/staging-power.sh" off >/dev/null
check "off twice keeps the remembered counts and stops no database again" \
"cloudwatch disable-alarm-actions writ-staging-api-no-healthy-targets writ-staging-db-cpu
scheduler DISABLED false
ecs update-service writ-staging-api 0
ecs update-service writ-staging-worker 0
ecs update-service writ-staging-web 0
ecs update-service writ-staging-zitadel 0"

: >"$STATE_DIR/log"
"$here/staging-power.sh" on >/dev/null
check "on starts and waits for the databases, then Zitadel, then the rest at their counts, then the purge and alarms" \
"rds start writ-staging
rds start writ-staging-zitadel
rds wait db-instance-available writ-staging
rds wait db-instance-available writ-staging-zitadel
ecs update-service writ-staging-zitadel 1
ecs update-service writ-staging-api 2
ecs update-service writ-staging-worker 1
ecs update-service writ-staging-web 1
scheduler ENABLED false
cloudwatch enable-alarm-actions writ-staging-api-no-healthy-targets writ-staging-db-cpu"

reset
"$here/staging-power.sh" off >/dev/null
echo stopping >"$STATE_DIR/db-writ-staging"
: >"$STATE_DIR/log"
"$here/staging-power.sh" on >/dev/null
check "on right after off waits for a database still stopping, then starts it" \
"rds wait db-instance-stopped writ-staging
rds start writ-staging
rds start writ-staging-zitadel
rds wait db-instance-available writ-staging
rds wait db-instance-available writ-staging-zitadel
ecs update-service writ-staging-zitadel 1
ecs update-service writ-staging-api 2
ecs update-service writ-staging-worker 1
ecs update-service writ-staging-web 1
scheduler ENABLED false
cloudwatch enable-alarm-actions writ-staging-api-no-healthy-targets writ-staging-db-cpu"

reset
rm "$STATE_DIR/svc-writ-staging-web" "$STATE_DIR/db-writ-staging-zitadel"
"$here/staging-power.sh" off >/dev/null
check "off skips what does not exist" \
"cloudwatch disable-alarm-actions writ-staging-api-no-healthy-targets writ-staging-db-cpu
scheduler DISABLED false
ecs tag writ-staging-api 2
ecs update-service writ-staging-api 0
ecs tag writ-staging-worker 1
ecs update-service writ-staging-worker 0
ecs tag writ-staging-zitadel 1
ecs update-service writ-staging-zitadel 0
rds stop writ-staging"

if "$here/staging-power.sh" sideways >/dev/null 2>&1; then echo "FAIL: an unknown command is refused"; fail=1; else echo "ok: an unknown command is refused"; fi

exit $fail
