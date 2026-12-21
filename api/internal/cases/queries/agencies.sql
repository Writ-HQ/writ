-- Agencies (migration 00106, decision 0098). See cases.sql for how these
-- queries are scoped to the tenant.

-- name: ListAgencies :many
SELECT * FROM agencies
WHERE deleted_at IS NULL
ORDER BY lower(name), id
LIMIT sqlc.arg(page_size);

-- name: CreateAgency :one
INSERT INTO agencies (tenant_id, name, email, response_days)
VALUES (current_tenant_id(), sqlc.arg(name), sqlc.arg(email), sqlc.arg(response_days))
RETURNING *;

-- name: GetLiveAgency :one
SELECT * FROM agencies WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateAgency :one
UPDATE agencies SET name = sqlc.arg(name), email = sqlc.arg(email), response_days = sqlc.arg(response_days)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteAgency :execrows
UPDATE agencies SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;
