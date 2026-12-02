-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- ExpireUnfinishedImports removes the file and preview of imports that
-- were never committed, and last changed before a time (any time, if
-- before is null). They cannot be committed any more.
-- name: ExpireUnfinishedImports :execrows
UPDATE imports
SET status = 'expired', file = NULL,
	check_result = CASE WHEN check_result IS NULL THEN NULL
		ELSE jsonb_set(check_result, '{preview}', '[]'::jsonb) END
WHERE tenant_id = current_tenant_id() AND status IN ('uploaded', 'checked')
	AND (sqlc.narg(before)::timestamptz IS NULL OR updated_at < sqlc.narg(before));

-- ClearFinishedImports removes the file and preview of imports that are
-- finished, and last changed before a time (any time, if before is null).
-- Their counts stay.
-- name: ClearFinishedImports :execrows
UPDATE imports
SET file = NULL,
	check_result = CASE WHEN check_result IS NULL THEN NULL
		ELSE jsonb_set(check_result, '{preview}', '[]'::jsonb) END
WHERE tenant_id = current_tenant_id() AND status IN ('committed', 'undone', 'failed')
	AND file IS NOT NULL
	AND (sqlc.narg(before)::timestamptz IS NULL OR updated_at < sqlc.narg(before));

-- name: ImportBeingCommitted :one
SELECT EXISTS (
	SELECT 1 FROM imports WHERE tenant_id = current_tenant_id() AND status = 'committing'
)::boolean AS committing;
