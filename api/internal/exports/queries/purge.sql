-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- ExpireAllExports forgets every file that is ready to download, and
-- returns their keys for the caller to delete from the store.
-- name: ExpireAllExports :many
WITH old AS (
	SELECT id, file_key FROM exports
	WHERE tenant_id = current_tenant_id() AND status = 'ready'
	FOR UPDATE
)
UPDATE exports e SET status = 'expired', file_key = NULL
FROM old WHERE e.id = old.id
RETURNING old.file_key::text AS file_key;
