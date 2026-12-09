-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them.

-- name: PurgeActivitiesOf :execrows
DELETE FROM activities
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeActivitiesDeletedBefore :execrows
DELETE FROM activities
WHERE tenant_id = current_tenant_id() AND deleted_at < sqlc.arg(before);
