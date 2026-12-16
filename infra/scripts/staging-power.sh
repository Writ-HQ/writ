#!/usr/bin/env bash
# Turns all of staging off, or back on, with one command (decision 0084).
#
#   infra/scripts/staging-power.sh off      stop everything that costs by the hour
#   infra/scripts/staging-power.sh on       start it again, in order
#   infra/scripts/staging-power.sh status   say what is on
#
# Off: the API, worker, web and Zitadel services go to no tasks (each
# service keeps its task count in the tag writ:desired-when-on), the
# nightly purge's schedule is disabled, alarm emails are held, and both
# databases stop. On: the databases start (several minutes), then
# Zitadel, then the API, worker and web app, then the purge and alarms.
#
# What stays on while off, and costs a little: the load balancer, the
# firewall, the NAT instance, storage, secrets and DNS.
#
# AWS starts a stopped database by itself after seven days. Running `off`
# again stops it again. A Terraform apply sets the services' task counts
# and the purge schedule back to Terraform's values: run `off` again after
# one if staging should stay off. Deploys fail while it is off (the
# database is stopped) and change nothing.
#
# Uses the AWS CLI with the caller's credentials (AWS_PROFILE,
# AWS_REGION); the names can be changed with the variables below.
set -euo pipefail

ENV_NAME="${WRIT_ENV:-staging}"
PREFIX="writ-$ENV_NAME"
CLUSTER="${WRIT_CLUSTER:-$PREFIX}"
REGION="${AWS_REGION:-ca-central-1}"
DATABASES=("$PREFIX" "$PREFIX-zitadel")
# Started in this order, stopped in the reverse.
FIRST_SERVICES=("$PREFIX-zitadel")
THEN_SERVICES=("$PREFIX-api" "$PREFIX-worker" "$PREFIX-web")
PURGE_SCHEDULE="$PREFIX-purge-retention"
SCHEDULE_GROUP="$PREFIX"
TAG="writ:desired-when-on"

aws() { command aws --region "$REGION" "$@"; }
say() { printf '%s\n' "$*"; }

service_exists() {
  [ "$(aws ecs describe-services --cluster "$CLUSTER" --services "$1" \
    --query 'services[0].status' --output text 2>/dev/null)" = "ACTIVE" ]
}

service_arn() {
  aws ecs describe-services --cluster "$CLUSTER" --services "$1" \
    --query 'services[0].serviceArn' --output text
}

desired() {
  aws ecs describe-services --cluster "$CLUSTER" --services "$1" \
    --query 'services[0].desiredCount' --output text
}

saved_count() {
  local v
  v=$(aws ecs list-tags-for-resource --resource-arn "$(service_arn "$1")" \
    --query "tags[?key=='$TAG'].value | [0]" --output text 2>/dev/null || true)
  case "$v" in '' | None | 0) echo 1 ;; *) echo "$v" ;; esac
}

stop_service() {
  local s=$1 n
  service_exists "$s" || { say "  $s: not there, skipped"; return; }
  n=$(desired "$s")
  if [ "$n" != "0" ]; then
    aws ecs tag-resource --resource-arn "$(service_arn "$s")" --tags "key=$TAG,value=$n" >/dev/null
  fi
  aws ecs update-service --cluster "$CLUSTER" --service "$s" --desired-count 0 >/dev/null
  say "  $s: 0 tasks (was $n)"
}

start_service() {
  local s=$1 n
  service_exists "$s" || { say "  $s: not there, skipped"; return; }
  n=$(saved_count "$s")
  aws ecs update-service --cluster "$CLUSTER" --service "$s" --desired-count "$n" >/dev/null
  say "  $s: $n task(s)"
}

db_status() {
  aws rds describe-db-instances --db-instance-identifier "$1" \
    --query 'DBInstances[0].DBInstanceStatus' --output text 2>/dev/null || echo missing
}

# The purge's schedule: update-schedule replaces every field, so the
# current definition is read and sent back with only its state changed.
set_purge() {
  local state=$1 current
  current=$(aws scheduler get-schedule --name "$PURGE_SCHEDULE" --group-name "$SCHEDULE_GROUP" --output json 2>/dev/null) ||
    { say "  purge schedule: not there, skipped"; return; }
  jq --arg state "$state" '{Name, GroupName, ScheduleExpression, ScheduleExpressionTimezone,
      StartDate, EndDate, Description, KmsKeyArn, Target, FlexibleTimeWindow,
      ActionAfterCompletion, State: $state} | with_entries(select(.value != null))' <<<"$current" \
    >"${TMPDIR:-/tmp}/writ-purge-schedule.json"
  aws scheduler update-schedule --cli-input-json "file://${TMPDIR:-/tmp}/writ-purge-schedule.json" >/dev/null
  rm -f "${TMPDIR:-/tmp}/writ-purge-schedule.json"
  say "  purge schedule: $state"
}

alarm_names() {
  aws cloudwatch describe-alarms --alarm-name-prefix "$PREFIX-" \
    --query 'MetricAlarms[].AlarmName' --output text | tr '\t' '\n' | grep -v '^$' || true
}

set_alarms() {
  local action=$1 names
  names=$(alarm_names)
  [ -n "$names" ] || { say "  alarms: none"; return; }
  # shellcheck disable=SC2086 # one argument per alarm name
  aws cloudwatch "$action-alarm-actions" --alarm-names $names
  say "  alarm emails: $([ "$action" = disable ] && echo held || echo on) ($(wc -l <<<"$names" | tr -d ' ') alarms)"
}

off() {
  say "Turning $ENV_NAME off."
  set_alarms disable
  set_purge DISABLED
  for s in "${THEN_SERVICES[@]}" "${FIRST_SERVICES[@]}"; do stop_service "$s"; done
  for db in "${DATABASES[@]}"; do
    case "$(db_status "$db")" in
      available)
        aws rds stop-db-instance --db-instance-identifier "$db" >/dev/null
        say "  $db: stopping (a few minutes)" ;;
      stopped | stopping) say "  $db: already off" ;;
      missing) say "  $db: not there, skipped" ;;
      *) say "  $db: $(db_status "$db"); run off again in a few minutes to stop it" ;;
    esac
  done
  say "Off. Turn it on with: make staging-on"
}

on() {
  say "Turning $ENV_NAME on."
  for db in "${DATABASES[@]}"; do
    case "$(db_status "$db")" in
      stopped)
        aws rds start-db-instance --db-instance-identifier "$db" >/dev/null
        say "  $db: starting" ;;
      stopping)
        # Turned off moments ago: RDS starts only a stopped instance, and
        # waiting for "available" alone would wait for ever.
        say "  $db: still stopping; starting it once stopped..."
        aws rds wait db-instance-stopped --db-instance-identifier "$db"
        aws rds start-db-instance --db-instance-identifier "$db" >/dev/null
        say "  $db: starting" ;;
      missing) say "  $db: not there, skipped" ;;
      *) say "  $db: $(db_status "$db")" ;;
    esac
  done
  for db in "${DATABASES[@]}"; do
    [ "$(db_status "$db")" = missing ] && continue
    say "  waiting for $db (often 5-10 minutes)..."
    aws rds wait db-instance-available --db-instance-identifier "$db"
  done
  for s in "${FIRST_SERVICES[@]}"; do start_service "$s"; done
  for s in "${THEN_SERVICES[@]}"; do start_service "$s"; done
  set_purge ENABLED
  set_alarms enable
  say "On. The services take a few minutes to become healthy."
}

status() {
  for db in "${DATABASES[@]}"; do say "  $db (database): $(db_status "$db")"; done
  for s in "${FIRST_SERVICES[@]}" "${THEN_SERVICES[@]}"; do
    if service_exists "$s"; then
      say "  $s: $(aws ecs describe-services --cluster "$CLUSTER" --services "$s" \
        --query 'services[0].[desiredCount,runningCount]' --output text | awk '{print $2 " of " $1 " tasks running"}')"
    else
      say "  $s: not there"
    fi
  done
}

case "${1:-}" in
  off) off ;;
  on) on ;;
  status) status ;;
  *)
    echo "usage: $0 off | on | status" >&2
    exit 2
    ;;
esac
