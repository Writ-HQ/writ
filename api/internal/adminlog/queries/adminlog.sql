-- name: InsertPlatformEvent :one
INSERT INTO platform_audit_log (actor_user_id, action, target_type, target_id, tenant_id, reason, metadata)
VALUES (current_user_id(), sqlc.arg(action), sqlc.arg(target_type), sqlc.narg(target_id),
	sqlc.narg(tenant_id), sqlc.narg(reason), sqlc.arg(metadata))
RETURNING id;

-- ListPlatformEvents returns the newest first (ids are UUIDv7, so in
-- the order they were made), after the cursor (the last row's id) when
-- there is one. Row-level security shows nothing to anyone but a
-- platform administrator.
-- name: ListPlatformEvents :many
SELECT id, actor_user_id, action, target_type, target_id, tenant_id, reason, metadata, created_at
FROM platform_audit_log
WHERE sqlc.narg(before_id)::uuid IS NULL OR id < sqlc.narg(before_id)::uuid
ORDER BY id DESC
LIMIT sqlc.arg(row_limit);
