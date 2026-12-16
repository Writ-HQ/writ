-- A workspace's sending domain (decision 0091). Every query runs inside
-- database.WithTenant, or database.WithSystem for the worker, except
-- SendingDomainsDue, which runs with no tenant.

-- name: GetSendingDomain :one
SELECT * FROM sending_domains
WHERE tenant_id = current_tenant_id() AND deleted_at IS NULL;

-- name: GetSendingDomainByID :one
SELECT * FROM sending_domains
WHERE tenant_id = current_tenant_id() AND id = sqlc.arg(id)
FOR UPDATE;

-- name: VerifiedSendingAddress :one
SELECT (local_part || '@' || domain)::text AS address FROM sending_domains
WHERE tenant_id = current_tenant_id() AND deleted_at IS NULL AND status = 'verified';

-- name: CreateSendingDomain :one
INSERT INTO sending_domains (tenant_id, domain, local_part, status, created_by)
VALUES (current_tenant_id(), sqlc.arg(domain), sqlc.arg(local_part), 'preparing', sqlc.arg(created_by))
RETURNING *;

-- name: SetSendingLocalPart :one
UPDATE sending_domains SET local_part = sqlc.arg(local_part)
WHERE tenant_id = current_tenant_id() AND deleted_at IS NULL
RETURNING *;

-- name: RemoveSendingDomain :one
UPDATE sending_domains SET deleted_at = now()
WHERE tenant_id = current_tenant_id() AND deleted_at IS NULL
RETURNING *;

-- name: SendingDomainPrepared :one
UPDATE sending_domains SET
	status = 'pending', identity_made = true, dkim_tokens = sqlc.arg(dkim_tokens),
	mail_from_mx = sqlc.arg(mail_from_mx), dkim_status = 'pending',
	expires_at = sqlc.arg(expires_at)
WHERE tenant_id = current_tenant_id() AND id = sqlc.arg(id) AND status = 'preparing'
RETURNING *;

-- name: SendingDomainChecked :one
UPDATE sending_domains SET
	status = sqlc.arg(status), dkim_status = sqlc.narg(dkim_status),
	mail_from_status = sqlc.narg(mail_from_status), dmarc = sqlc.narg(dmarc),
	verified_at = CASE WHEN sqlc.arg(status)::text = 'verified' AND status <> 'verified' THEN now() ELSE verified_at END,
	last_checked_at = now()
WHERE tenant_id = current_tenant_id() AND id = sqlc.arg(id)
RETURNING *;

-- name: SendingDomainFailed :one
UPDATE sending_domains SET
	status = 'failed', failure = sqlc.arg(failure), identity_made = sqlc.arg(identity_made),
	last_checked_at = now()
WHERE tenant_id = current_tenant_id() AND id = sqlc.arg(id)
RETURNING *;

-- name: SendingIdentityDeleted :exec
UPDATE sending_domains SET identity_made = false
WHERE tenant_id = current_tenant_id() AND id = sqlc.arg(id);

-- name: SendingDomainsDue :many
SELECT tenant_id::uuid AS tenant_id, id::uuid AS id FROM sending_domains_due(sqlc.arg(verified_before)::timestamptz);

-- name: PurgeRemovedSendingDomains :execrows
DELETE FROM sending_domains
WHERE tenant_id = current_tenant_id() AND deleted_at IS NOT NULL AND deleted_at < sqlc.arg(before)
  AND NOT identity_made;
