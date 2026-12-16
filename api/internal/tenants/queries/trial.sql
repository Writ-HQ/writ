-- TenantsOnTrial runs inside database.WithSystem with no tenant, for the
-- hourly trial notices: it is the one query that sees past a tenant, through the tenants_on_trial
-- database function, which says only which live tenants are on a trial
-- and when it ends (migration 00070).
-- name: TenantsOnTrial :many
SELECT tenant_id::uuid AS tenant_id, trial_ends_at::timestamptz AS trial_ends_at FROM tenants_on_trial();

-- ActiveOwners lists the users who are active owners of the current
-- tenant, in the order they joined.
-- name: ActiveOwners :many
SELECT user_id FROM memberships
WHERE tenant_id = current_tenant_id()
  AND role = 'owner'
  AND status = 'active'
  AND deleted_at IS NULL
ORDER BY id;

-- LiveTenants, like TenantsOnTrial, runs with no tenant: it lists every
-- live tenant through the live_tenants function (migration 00086), for
-- jobs that visit each one.
-- name: LiveTenants :many
SELECT tenant_id::uuid AS tenant_id FROM live_tenants();

-- name: ActiveManagers :many
SELECT user_id FROM memberships
WHERE tenant_id = current_tenant_id()
  AND role IN ('owner', 'admin')
  AND status = 'active'
  AND deleted_at IS NULL
ORDER BY id;
