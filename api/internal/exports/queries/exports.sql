-- The exports module's table is under row-level security with the tenant's
-- own rows only (migration 00021). Every query here runs inside
-- database.WithTenant.

-- name: CreateExport :one
INSERT INTO exports (tenant_id, status, list_id, language, created_by)
VALUES (current_tenant_id(), 'preparing', sqlc.narg(list_id), sqlc.arg(language), sqlc.arg(created_by))
RETURNING id, tenant_id, status, list_id, language, people_count, size_bytes, failure, ready_at, expires_at,
	created_by, created_at, updated_at;

-- GetExport leaves the file out; GetExportFile reads it.
-- name: GetExport :one
SELECT id, tenant_id, status, list_id, language, people_count, size_bytes, failure, ready_at, expires_at,
	created_by, created_at, updated_at
FROM exports WHERE id = $1;

-- name: GetExportForUpdate :one
SELECT id, tenant_id, status, list_id, language, people_count, size_bytes, failure, ready_at, expires_at,
	created_by, created_at, updated_at
FROM exports WHERE id = $1 FOR UPDATE;

-- name: GetExportFile :one
SELECT file_key::text AS file_key FROM exports WHERE id = $1 AND status = 'ready' AND expires_at > now();

-- ListExports returns one page of the tenant's exports, newest first.
-- name: ListExports :many
SELECT id, tenant_id, status, list_id, language, people_count, size_bytes, failure, ready_at, expires_at,
	created_by, created_at, updated_at
FROM exports
WHERE sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id < sqlc.arg(after)::uuid
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: SetReady :one
UPDATE exports SET status = 'ready', file_key = sqlc.arg(file_key), people_count = sqlc.arg(people_count),
	size_bytes = sqlc.arg(size_bytes), ready_at = sqlc.arg(ready_at), expires_at = sqlc.arg(expires_at)
WHERE id = sqlc.arg(id)
RETURNING id, tenant_id, status, list_id, language, people_count, size_bytes, failure, ready_at, expires_at,
	created_by, created_at, updated_at;

-- name: SetFailed :exec
UPDATE exports SET status = 'failed', failure = sqlc.arg(failure) WHERE id = sqlc.arg(id);

-- SetExpired forgets the file of a ready export whose time is up, and
-- returns its key for the caller to delete from the store (none if the
-- export was not ready or its time is not up).
-- name: SetExpired :many
WITH old AS (
	SELECT x.id, x.file_key FROM exports x
	WHERE x.id = sqlc.arg(export_id)::uuid AND x.status = 'ready' AND x.expires_at <= now()
	FOR UPDATE
)
UPDATE exports e SET status = 'expired', file_key = NULL
FROM old WHERE e.id = old.id
RETURNING old.file_key::text AS file_key;
