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

-- IssueEmailedInvitation gives a pending, emailed invitation of a live
-- tenant that has not been sent, or tried, a new token hash, and marks it
-- as being sent, in one statement: whatever happens next, the job never
-- issues it again (at most once). It returns the invitation with its
-- tenant's name, language and time zone. No row: there is nothing to send.
-- name: IssueEmailedInvitation :one
UPDATE invitations i SET token_hash = sqlc.arg(token_hash), email_sending_at = now()
FROM tenants t
WHERE i.id = sqlc.arg(id) AND i.tenant_id = current_tenant_id() AND t.id = i.tenant_id
	AND t.deleted_at IS NULL
	AND i.delivery = 'email' AND i.emailed_at IS NULL AND i.email_sending_at IS NULL AND i.email_rejected_at IS NULL
	AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()
RETURNING i.id, i.email, i.role, i.invited_by, i.expires_at, t.name AS tenant_name, t.default_locale, t.time_zone;

-- MarkInvitationEmailed records that the provider took the email.
-- name: MarkInvitationEmailed :one
UPDATE invitations SET emailed_at = now()
WHERE id = $1 AND tenant_id = current_tenant_id()
	AND delivery = 'email' AND email_sending_at IS NOT NULL AND emailed_at IS NULL
RETURNING id, role, invited_by;

-- MarkInvitationEmailRejected records that the provider refused the
-- address for good.
-- name: MarkInvitationEmailRejected :one
UPDATE invitations SET email_rejected_at = now()
WHERE id = $1 AND tenant_id = current_tenant_id()
	AND delivery = 'email' AND email_sending_at IS NOT NULL AND emailed_at IS NULL AND email_rejected_at IS NULL
RETURNING id, role, invited_by;

-- ReleaseInvitationEmail undoes IssueEmailedInvitation's mark when the
-- provider said the message did not go, so that the job, tried again,
-- issues a new token and sends it.
-- name: ReleaseInvitationEmail :execrows
UPDATE invitations SET email_sending_at = NULL
WHERE id = $1 AND tenant_id = current_tenant_id()
	AND email_sending_at IS NOT NULL AND emailed_at IS NULL AND email_rejected_at IS NULL;

-- RevokePendingInvitationsBy revokes the current tenant's pending
-- invitations sent by one user (all of them, or only those to be an
-- owner): the user has left the team or has a role that may no longer
-- send them. Call it after LockCurrentTenant.
-- name: RevokePendingInvitationsBy :many
UPDATE invitations
SET revoked_at = now()
WHERE tenant_id = current_tenant_id()
  AND invited_by = sqlc.arg(invited_by)
  AND (NOT sqlc.arg(owner_only)::bool OR role = 'owner')
  AND accepted_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > now()
RETURNING id, role;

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

-- FindInvitationByToken is the pending invitation a token was made for, in
-- any tenant (migration 00081). It runs with no tenant set.
-- name: FindInvitationByToken :one
SELECT f.tenant_id::uuid AS tenant_id, f.invitation_id::uuid AS invitation_id
FROM find_invitation(sqlc.arg(token_hash)::bytea) AS f;

-- InvitationIsTo reports whether a pending invitation of the current,
-- live tenant is to this address. It runs inside database.WithSystem.
-- name: InvitationIsTo :one
SELECT EXISTS (
	SELECT 1 FROM invitations i JOIN tenants t ON t.id = i.tenant_id
	WHERE i.id = sqlc.arg(id) AND i.tenant_id = current_tenant_id()
	  AND lower(i.email) = lower(sqlc.arg(email))
	  AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()
	  AND t.deleted_at IS NULL
);
