-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- PurgeCaseIDs returns the cases of the people, or the cases deleted
-- before a time.
-- name: PurgeCaseIDsOfPeople :many
SELECT id FROM cases
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeCaseIDsDeletedBefore :many
SELECT id FROM cases
WHERE tenant_id = current_tenant_id() AND deleted_at < sqlc.arg(before);

-- name: PurgeCaseEvents :execrows
DELETE FROM case_events
WHERE tenant_id = current_tenant_id() AND case_id = ANY(sqlc.arg(case_ids)::uuid[]);

-- name: PurgeCaseNotes :execrows
DELETE FROM case_notes
WHERE tenant_id = current_tenant_id() AND case_id = ANY(sqlc.arg(case_ids)::uuid[]);

-- name: PurgeCases :execrows
DELETE FROM cases
WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(case_ids)::uuid[]);

-- PurgeAgenciesDeletedBefore removes agencies deleted before a time.
-- name: PurgeAgenciesDeletedBefore :execrows
DELETE FROM agencies
WHERE tenant_id = current_tenant_id() AND deleted_at < sqlc.arg(before);
