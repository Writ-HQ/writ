-- Case topics (migration 00016). See cases.sql for how these queries are
-- scoped to the tenant.

-- ListTopics returns one page of the tenant's live topics in name order.
-- name: ListTopics :many
SELECT * FROM case_topics t
WHERE t.deleted_at IS NULL
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
	OR (lower(t.name), t.id) > (SELECT lower(a.name), a.id FROM case_topics a WHERE a.id = sqlc.arg(after)::uuid))
ORDER BY lower(t.name), t.id
LIMIT sqlc.arg(page_size);

-- name: CreateTopic :one
INSERT INTO case_topics (tenant_id, name) VALUES (current_tenant_id(), sqlc.arg(name))
RETURNING *;

-- name: GetLiveTopic :one
SELECT * FROM case_topics WHERE id = $1 AND deleted_at IS NULL;

-- name: GetTopicForUpdate :one
SELECT * FROM case_topics WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- ListTopicsByID returns topics whether or not they have been deleted: a
-- case keeps the topic it was filed under.
-- name: ListTopicsByID :many
SELECT * FROM case_topics WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: RenameTopic :one
UPDATE case_topics SET name = sqlc.arg(name) WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteTopic :execrows
UPDATE case_topics SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;
