-- A person's timeline (decision 0054): when each of their live cases was
-- opened, closed and reopened, newest first, before (created_at, id) when
-- before_at is given.

-- name: ListTimelineMilestones :many
SELECT e.id, e.case_id, c.number, c.summary, e.actor_id, e.created_at,
	(CASE WHEN e.action = 'created' THEN 'opened'
		WHEN e.changes->'status'->>'to' = 'closed' THEN 'closed'
		ELSE 'reopened' END)::text AS milestone
FROM case_events e
JOIN cases c ON c.tenant_id = e.tenant_id AND c.id = e.case_id
WHERE c.person_id = sqlc.arg(person_id) AND c.deleted_at IS NULL
	AND (e.action = 'created' OR (e.action = 'changed' AND (
		e.changes->'status'->>'to' = 'closed' OR e.changes->'status'->>'from' = 'closed')))
	AND (sqlc.narg(before_at)::timestamptz IS NULL OR (e.created_at, e.id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY e.created_at DESC, e.id DESC
LIMIT sqlc.arg(page_size);

-- name: TimelineMilestoneAt :one
SELECT e.created_at
FROM case_events e
JOIN cases c ON c.tenant_id = e.tenant_id AND c.id = e.case_id
WHERE e.id = sqlc.arg(id) AND c.person_id = sqlc.arg(person_id) AND c.deleted_at IS NULL
	AND (e.action = 'created' OR (e.action = 'changed' AND (
		e.changes->'status'->>'to' = 'closed' OR e.changes->'status'->>'from' = 'closed')));
