-- invitations is under row-level security. Inside a tenant
-- (database.WithTenant) it shows that tenant's invitations, and also the
-- caller's own pending invitations from other tenants
-- (invitations_invitee_select), so every query made inside a tenant
-- filters by current_tenant_id() itself, as the team queries do. The
-- invitee's queries run inside database.WithUser, where only the invitee
-- policy applies.
--
-- A pending invitation is one not accepted, not revoked and not past
-- expires_at.

-- name: CreateInvitation :one
INSERT INTO invitations (tenant_id, email, role, token_hash, invited_by, delivery, expires_at)
VALUES (
	sqlc.arg(tenant_id), sqlc.arg(email), sqlc.arg(role), sqlc.arg(token_hash), sqlc.arg(invited_by),
	sqlc.arg(delivery), now() + sqlc.arg(lifetime_days)::int * interval '1 day'
)
RETURNING *;

-- The email job's queries run inside database.WithSystem for the tenant.

-- IssueEmailedInvitation gives a pending, emailed invitation that has not
-- been emailed yet a new token hash, and returns it with its tenant's name
-- and language. No row: there is nothing to send.
-- name: IssueEmailedInvitation :one
UPDATE invitations i SET token_hash = sqlc.arg(token_hash)
FROM tenants t
WHERE i.id = sqlc.arg(id) AND t.id = i.tenant_id
	AND i.delivery = 'email' AND i.emailed_at IS NULL
	AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()
RETURNING i.id, i.email, i.role, i.invited_by, i.expires_at, t.name AS tenant_name, t.default_locale;

-- name: MarkInvitationEmailed :exec
UPDATE invitations SET emailed_at = now()
WHERE id = $1 AND delivery = 'email' AND emailed_at IS NULL;

-- RevokeOpenInvitationsTo revokes the current tenant's open invitations
-- to an address, whatever its case: one being replaced, or one that
-- expired without being revoked.
-- name: RevokeOpenInvitationsTo :many
UPDATE invitations
SET revoked_at = now()
WHERE tenant_id = current_tenant_id()
  AND lower(email) = lower(sqlc.arg(email))
  AND accepted_at IS NULL
  AND revoked_at IS NULL
RETURNING id, role;

-- CountPendingInvitations: call it after LockCurrentTenant.
-- name: CountPendingInvitations :one
SELECT count(*) FROM invitations
WHERE tenant_id = current_tenant_id()
  AND accepted_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > now();

-- ListPendingInvitations is one page of the current tenant's pending
-- invitations, oldest first. Pass the zero UUID for the first page.
-- name: ListPendingInvitations :many
SELECT * FROM invitations
WHERE tenant_id = current_tenant_id()
  AND accepted_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > now()
  AND id > sqlc.arg(after)
ORDER BY id
LIMIT sqlc.arg(page_size);

-- GetPendingInvitationForUpdate returns one of the current tenant's
-- pending invitations and locks it until the transaction ends.
-- name: GetPendingInvitationForUpdate :one
SELECT * FROM invitations
WHERE id = $1
  AND tenant_id = current_tenant_id()
  AND accepted_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > now()
FOR UPDATE;

-- name: RevokeInvitation :execrows
UPDATE invitations
SET revoked_at = now()
WHERE id = $1
  AND tenant_id = current_tenant_id()
  AND accepted_at IS NULL
  AND revoked_at IS NULL;

-- name: MarkInvitationAccepted :execrows
UPDATE invitations
SET accepted_at = now(), accepted_by = sqlc.arg(accepted_by)
WHERE id = sqlc.arg(id)
  AND tenant_id = current_tenant_id()
  AND accepted_at IS NULL
  AND revoked_at IS NULL;

-- FindInvitationForInvitee runs inside database.WithUser, for the invited
-- person before they are a member. Row-level security shows only pending
-- invitations to the caller's own verified address, and the tenants they
-- come from. The query repeats both conditions, with the address the API
-- holds for the caller, so neither layer rests on the other.
-- name: FindInvitationForInvitee :one
SELECT sqlc.embed(i), t.name AS tenant_name, t.kind AS tenant_kind
FROM invitations i
JOIN tenants t ON t.id = i.tenant_id
WHERE i.token_hash = sqlc.arg(token_hash)
  AND lower(i.email) = lower(sqlc.arg(email))
  AND i.accepted_at IS NULL
  AND i.revoked_at IS NULL
  AND i.expires_at > now()
  AND t.deleted_at IS NULL;
