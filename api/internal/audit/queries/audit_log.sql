-- Every query here must run inside database.WithTenant. There are no
-- UPDATE or DELETE queries, and there must never be: audit_log is
-- append-only. The one exception is the purge tool's, in purge.sql, which
-- the database allows only inside database.WithPurge.

-- name: InsertAuditEvent :one
INSERT INTO audit_log (tenant_id, actor_user_id, action, entity_type, entity_id, metadata, ip)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListAuditEvents :many
SELECT * FROM audit_log
ORDER BY created_at DESC, id DESC
LIMIT $1;

-- ListAuditPage is one page of the tenant's audit log, newest first, for
-- its owners (decision 0043). after is the id of the last event on the
-- previous page; one from another tenant matches nothing.
-- name: ListAuditPage :many
SELECT * FROM audit_log
WHERE (sqlc.narg(actor)::uuid IS NULL OR actor_user_id = sqlc.narg(actor)::uuid)
	AND (sqlc.narg(entity_type)::text IS NULL OR entity_type = sqlc.narg(entity_type)::text)
	AND (sqlc.narg(entity_id)::uuid IS NULL OR entity_id = sqlc.narg(entity_id)::uuid)
	AND (sqlc.narg(after)::uuid IS NULL
		OR (created_at, id) < (SELECT a.created_at, a.id FROM audit_log a WHERE a.id = sqlc.narg(after)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size);
