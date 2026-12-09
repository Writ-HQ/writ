-- A person's timeline (decision 0054): the conversations linked to them,
-- by their latest message, newest first, before (last_message_at, id)
-- when before_at is given.

-- name: ListTimelineThreads :many
SELECT t.id, a.platform, a.name AS account_name, t.status, t.last_message_at
FROM social_threads t
JOIN social_accounts a ON a.tenant_id = t.tenant_id AND a.id = t.account_id
WHERE t.person_id = sqlc.arg(person_id) AND t.deleted_at IS NULL
	AND (sqlc.narg(before_at)::timestamptz IS NULL OR (t.last_message_at, t.id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY t.last_message_at DESC, t.id DESC
LIMIT sqlc.arg(page_size);

-- name: TimelineThreadAt :one
SELECT last_message_at FROM social_threads
WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id) AND deleted_at IS NULL;
