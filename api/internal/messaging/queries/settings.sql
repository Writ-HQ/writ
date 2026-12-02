-- The messaging module's tables are under row-level security with the
-- tenant's own rows only (migration 00024). Every query here runs inside
-- database.WithTenant, or database.WithSystem where no user is acting.

-- name: GetMailSettings :one
SELECT * FROM mail_settings WHERE tenant_id = current_tenant_id();

-- name: PutMailSettings :one
INSERT INTO mail_settings (tenant_id, from_name, reply_to, postal_address, updated_by)
VALUES (current_tenant_id(), sqlc.arg(from_name), sqlc.arg(reply_to), sqlc.arg(postal_address), sqlc.arg(updated_by))
ON CONFLICT (tenant_id) DO UPDATE SET
	from_name = EXCLUDED.from_name, reply_to = EXCLUDED.reply_to,
	postal_address = EXCLUDED.postal_address, updated_by = EXCLUDED.updated_by
RETURNING *;
