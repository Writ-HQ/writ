-- RecordError records one occurrence through record_error, which any
-- connection of the application may call (decision 0079).
-- name: RecordError :one
SELECT record_error(
	sqlc.arg(fingerprint)::bytea, sqlc.arg(service)::text, sqlc.arg(level)::text, sqlc.arg(error_type)::text,
	sqlc.arg(summary)::text, sqlc.arg(route)::text, sqlc.arg(job_kind)::text, sqlc.arg(release)::text,
	sqlc.arg(environment)::text, sqlc.arg(request_id)::text, sqlc.narg(status_code)::integer,
	sqlc.narg(tenant_id)::uuid, sqlc.narg(user_id)::uuid, sqlc.arg(frames)::jsonb
)::uuid AS group_id;

-- The reads below run inside database.WithUser as a platform
-- administrator: row-level security shows anyone else nothing.

-- ListErrorGroups returns groups by when they were last seen, newest
-- first, after the cursor (a last-seen time and an id) when given, with
-- how many occurrences were kept in the last day and week.
-- name: ListErrorGroups :many
SELECT g.id, g.service, g.level, g.error_type, g.summary, g.route, g.job_kind, g.status, g.occurrences,
	g.first_seen_at, g.last_seen_at,
	(SELECT count(*) FROM error_events e WHERE e.group_id = g.id AND e.occurred_at >= sqlc.arg(day)::timestamptz)::bigint AS last_day,
	(SELECT count(*) FROM error_events e WHERE e.group_id = g.id AND e.occurred_at >= sqlc.arg(week)::timestamptz)::bigint AS last_week
FROM error_groups g
WHERE (sqlc.narg(status)::text IS NULL OR g.status = sqlc.narg(status)::text)
	AND (sqlc.narg(service)::text IS NULL OR g.service = sqlc.narg(service)::text)
	AND (sqlc.narg(after_seen)::timestamptz IS NULL
		OR (g.last_seen_at, g.id) < (sqlc.narg(after_seen)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY g.last_seen_at DESC, g.id DESC
LIMIT sqlc.arg(row_limit);

-- name: GetErrorGroup :one
SELECT g.id, g.service, g.level, g.error_type, g.summary, g.route, g.job_kind, g.status, g.occurrences,
	g.first_seen_at, g.last_seen_at,
	(SELECT count(*) FROM error_events e WHERE e.group_id = g.id AND e.occurred_at >= sqlc.arg(day)::timestamptz)::bigint AS last_day,
	(SELECT count(*) FROM error_events e WHERE e.group_id = g.id AND e.occurred_at >= sqlc.arg(week)::timestamptz)::bigint AS last_week
FROM error_groups g
WHERE g.id = sqlc.arg(id);

-- name: ListErrorEvents :many
SELECT id, occurred_at, release, environment, request_id, status_code, tenant_id, user_id, frames
FROM error_events
WHERE group_id = sqlc.arg(group_id)
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- LockErrorGroup locks the group for a change of status, returning the
-- status it has and its type.
-- name: LockErrorGroup :one
SELECT status, error_type FROM error_groups WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: SetErrorGroupStatus :exec
UPDATE error_groups SET status = sqlc.arg(status), updated_at = now() WHERE id = sqlc.arg(id);

-- name: CountErrorGroups :one
SELECT count(*) FILTER (WHERE first_seen_at >= sqlc.arg(since)::timestamptz)::bigint AS new_since,
	count(*) FILTER (WHERE status = 'open')::bigint AS open
FROM error_groups;

-- The purge's, inside database.WithPurge.

-- name: PurgeErrorEvents :execrows
DELETE FROM error_events WHERE occurred_at < sqlc.arg(before)::timestamptz;

-- name: PurgeErrorGroups :execrows
DELETE FROM error_groups g
WHERE g.last_seen_at < sqlc.arg(before)::timestamptz
	AND NOT EXISTS (SELECT 1 FROM error_events e WHERE e.group_id = g.id);

-- name: TakeErrorAlerts :many
SELECT id::uuid AS id, service::text AS service, level::text AS level, error_type::text AS error_type,
	summary::text AS summary, route::text AS route, job_kind::text AS job_kind,
	occurrences::bigint AS occurrences, last_seen_at::timestamptz AS last_seen_at, reopened::boolean AS reopened
FROM take_error_alerts();

-- name: PlatformAdminIDs :many
SELECT a::uuid AS id FROM platform_admin_ids() AS a;
