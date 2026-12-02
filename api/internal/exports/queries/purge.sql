-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- ExpireAllExports removes every file that is ready to download.
-- name: ExpireAllExports :execrows
UPDATE exports SET status = 'expired', file = NULL
WHERE tenant_id = current_tenant_id() AND status = 'ready';
