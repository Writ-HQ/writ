-- The imports module's table is under row-level security with the tenant's
-- own rows only (migration 00020). Every query here runs inside
-- database.WithTenant.

-- CreateImport records an upload whose file is already in the store under
-- file_key (files.ImportKey of the tenant and id).
-- name: CreateImport :one
INSERT INTO imports (id, tenant_id, status, file_key, delimiter, columns, row_count, created_by, source, mailchimp)
VALUES (sqlc.arg(id), current_tenant_id(), 'uploaded', sqlc.arg(file_key), sqlc.arg(delimiter), sqlc.arg(columns),
	sqlc.arg(row_count), sqlc.arg(created_by), sqlc.arg(source), sqlc.arg(mailchimp))
RETURNING *;

-- name: GetImport :one
SELECT * FROM imports WHERE id = $1;

-- name: GetImportForUpdate :one
SELECT * FROM imports WHERE id = $1 FOR UPDATE;

-- ListImports returns one page of the tenant's imports, newest first.
-- name: ListImports :many
SELECT * FROM imports
WHERE sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id < sqlc.arg(after)::uuid
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: SetChecked :one
UPDATE imports SET status = 'checked', mapping = sqlc.arg(mapping), options = sqlc.arg(options),
	check_result = sqlc.arg(check_result)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetStatus :one
UPDATE imports SET status = sqlc.arg(status) WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetCommitted :one
UPDATE imports SET status = 'committed', created_count = sqlc.arg(created_count),
	skipped_count = sqlc.arg(skipped_count), committed_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetUndone :one
UPDATE imports SET status = 'undone', undone_count = sqlc.arg(undone_count), undone_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;
