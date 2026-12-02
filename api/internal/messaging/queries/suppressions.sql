-- name: Suppress :exec
INSERT INTO email_suppressions (tenant_id, address_hash, reason)
VALUES (current_tenant_id(), sqlc.arg(address_hash), sqlc.arg(reason))
ON CONFLICT (tenant_id, address_hash) DO NOTHING;

-- name: SuppressedAmong :many
SELECT address_hash FROM email_suppressions
WHERE tenant_id = current_tenant_id() AND address_hash = ANY(sqlc.arg(hashes)::bytea[]);
