-- Every query here must run inside database.WithTenant. Row-level security
-- restricts them to the current tenant; they deliberately do not filter by
-- tenant_id themselves, so a missing tenant context returns nothing rather
-- than the wrong tenant's rows.

-- name: CreateMembership :one
INSERT INTO memberships (tenant_id, user_id, role, status)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetMembership :one
SELECT * FROM memberships
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListMemberships :many
SELECT * FROM memberships
WHERE deleted_at IS NULL
ORDER BY id;

-- name: UpdateMembershipRole :execrows
UPDATE memberships
SET role = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: SoftDeleteMembership :execrows
UPDATE memberships
SET deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- The team queries below filter by the current tenant themselves, unlike
-- the ones above. memberships_own_select also shows the caller their own
-- memberships in every other tenant, so without the filter a team list
-- would include them, and counting owners would count the caller's other
-- tenants too.

-- ListActiveMembers is one page of the current tenant's team: its active,
-- undeleted members in the order they joined (ids are UUIDv7). Pass the
-- zero UUID for the first page.
-- name: ListActiveMembers :many
SELECT * FROM memberships
WHERE tenant_id = current_tenant_id()
  AND status = 'active'
  AND deleted_at IS NULL
  AND id > sqlc.arg(after)
ORDER BY id
LIMIT sqlc.arg(page_size);

-- GetActiveMemberForUpdate returns one active member of the current
-- tenant and locks the row until the transaction ends.
-- name: GetActiveMemberForUpdate :one
SELECT * FROM memberships
WHERE id = $1
  AND tenant_id = current_tenant_id()
  AND status = 'active'
  AND deleted_at IS NULL
FOR UPDATE;

-- CountActiveOwners counts the current tenant's active owners. Call it
-- only after LockCurrentTenant, so that no other change to the team can
-- run between the count and the change that relies on it.
-- name: CountActiveOwners :one
SELECT count(*) FROM memberships
WHERE tenant_id = current_tenant_id()
  AND role = 'owner'
  AND status = 'active'
  AND deleted_at IS NULL;

-- name: SetMemberRole :one
UPDATE memberships
SET role = sqlc.arg(role)
WHERE id = sqlc.arg(id)
  AND tenant_id = current_tenant_id()
  AND deleted_at IS NULL
RETURNING *;

-- name: RemoveMember :execrows
UPDATE memberships
SET deleted_at = now()
WHERE id = $1
  AND tenant_id = current_tenant_id()
  AND deleted_at IS NULL;

-- CountActiveMembersAmong counts how many of the given users are active
-- members of the current tenant.
-- name: CountActiveMembersAmong :one
SELECT count(*) FROM memberships
WHERE tenant_id = current_tenant_id()
  AND user_id = ANY(sqlc.arg(user_ids)::uuid[])
  AND status = 'active'
  AND deleted_at IS NULL;

-- GetMembershipOfUserForUpdate returns the user's membership of the
-- current tenant in whatever state, removed included, and locks it.
-- name: GetMembershipOfUserForUpdate :one
SELECT * FROM memberships
WHERE tenant_id = current_tenant_id()
  AND user_id = $1
FOR UPDATE;

-- RejoinMember brings back a removed member with a new role.
-- name: RejoinMember :one
UPDATE memberships
SET role = sqlc.arg(role), status = 'active', deleted_at = NULL
WHERE id = sqlc.arg(id)
  AND tenant_id = current_tenant_id()
  AND deleted_at IS NOT NULL
RETURNING *;

-- ActiveRolesOf returns the roles of those of the users who are active
-- members of the current tenant.
-- name: ActiveRolesOf :many
SELECT user_id, role FROM memberships
WHERE tenant_id = current_tenant_id()
  AND status = 'active'
  AND deleted_at IS NULL
  AND user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- ClosingMembershipsForUpdate locks every membership the user still has
-- in the current tenant (active, suspended or invited), for closing their
-- account (decision 0078). Call it holding the tenant's lock.
-- name: ClosingMembershipsForUpdate :many
SELECT * FROM memberships
WHERE user_id = $1
  AND tenant_id = current_tenant_id()
  AND deleted_at IS NULL
FOR UPDATE;
