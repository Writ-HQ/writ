-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- ExpireUnfinishedImports forgets the file and the preview of imports that
-- were never committed, and last changed before a time (any time, if
-- before is null). They cannot be committed any more. It returns the
-- files' keys, for the caller to delete from the store.
-- name: ExpireUnfinishedImports :many
WITH old AS (
	SELECT id, file_key FROM imports
	WHERE tenant_id = current_tenant_id() AND status IN ('uploaded', 'checked')
		AND (sqlc.narg(before)::timestamptz IS NULL OR updated_at < sqlc.narg(before))
	FOR UPDATE
)
UPDATE imports i
SET status = 'expired', file_key = NULL,
	check_result = CASE WHEN i.check_result IS NULL THEN NULL
		ELSE jsonb_set(i.check_result, '{preview}', '[]'::jsonb) END
FROM old WHERE i.id = old.id
RETURNING old.file_key::text AS file_key;

-- ClearFinishedImports forgets the file and preview of imports that are
-- finished, and last changed before a time (any time, if before is null).
-- Their counts stay. It returns the files' keys, as above.
-- name: ClearFinishedImports :many
WITH old AS (
	SELECT id, file_key FROM imports
	WHERE tenant_id = current_tenant_id() AND status IN ('committed', 'undone', 'failed')
		AND file_key IS NOT NULL
		AND (sqlc.narg(before)::timestamptz IS NULL OR updated_at < sqlc.narg(before))
	FOR UPDATE
)
UPDATE imports i
SET file_key = NULL,
	check_result = CASE WHEN i.check_result IS NULL THEN NULL
		ELSE jsonb_set(i.check_result, '{preview}', '[]'::jsonb) END
FROM old WHERE i.id = old.id
RETURNING old.file_key::text AS file_key;

-- name: ImportBeingCommitted :one
SELECT EXISTS (
	SELECT 1 FROM imports WHERE tenant_id = current_tenant_id() AND status = 'committing'
)::boolean AS committing;
