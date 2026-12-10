-- TenantsOnTrial runs inside database.WithSystem with no tenant: it is the
-- one query that sees past a tenant, through the tenants_on_trial
-- database function, which says only which live tenants are on a trial
-- and when it ends (migration 00070).
-- name: TenantsOnTrial :many
SELECT tenant_id::uuid AS tenant_id, trial_ends_at::timestamptz AS trial_ends_at FROM tenants_on_trial();

-- RecordTrialNotice records that the notice of this kind for the trial
-- ending at trial_ends_at is going out, inside database.WithSystem for the
-- tenant. No row means it went before.
-- name: RecordTrialNotice :one
INSERT INTO trial_notices (tenant_id, kind, trial_ends_at)
VALUES (current_tenant_id(), sqlc.arg(kind), sqlc.arg(trial_ends_at))
ON CONFLICT (tenant_id, kind, trial_ends_at) DO NOTHING
RETURNING id;

-- ActiveOwners lists the users who are active owners of the current
-- tenant, in the order they joined.
-- name: ActiveOwners :many
SELECT user_id FROM memberships
WHERE tenant_id = current_tenant_id()
  AND role = 'owner'
  AND status = 'active'
  AND deleted_at IS NULL
ORDER BY id;
