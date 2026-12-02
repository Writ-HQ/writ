-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- name: PurgeAuditEventsBefore :execrows
DELETE FROM audit_log
WHERE tenant_id = current_tenant_id() AND created_at < sqlc.arg(before);
