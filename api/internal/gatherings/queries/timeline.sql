-- A person's answers on their timeline, at when they answered
-- (confirmed_at).

-- name: Timeline :many
-- Newest first, before (before_at, before_id) when before_at is given.
SELECT r.id, r.confirmed_at::timestamptz AS at, r.status, r.added_by, e.id AS event_id, e.title_en, e.title_fr, e.starts_at
FROM event_rsvps r
JOIN events e ON e.tenant_id = r.tenant_id AND e.id = r.event_id
WHERE r.person_id = sqlc.arg(person_id) AND r.status <> 'pending' AND r.confirmed_at IS NOT NULL AND e.deleted_at IS NULL
	AND (sqlc.narg(before_at)::timestamptz IS NULL
		OR (r.confirmed_at, r.id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY r.confirmed_at DESC, r.id DESC
LIMIT sqlc.arg(page_size);

-- name: TimelineAt :one
-- When an answer on a person's timeline was given: cursors carry ids only.
SELECT r.confirmed_at::timestamptz FROM event_rsvps r
JOIN events e ON e.tenant_id = r.tenant_id AND e.id = r.event_id
WHERE r.id = sqlc.arg(id) AND r.person_id = sqlc.arg(person_id) AND r.status <> 'pending' AND r.confirmed_at IS NOT NULL
	AND e.deleted_at IS NULL;
