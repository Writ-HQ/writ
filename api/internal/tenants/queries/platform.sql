-- Platform administrators' views of workspaces (decision 0076). Each runs
-- inside database.WithUser; the functions check the caller (migration
-- 00088).

-- name: PlatformWorkspaceCounts :many
SELECT kind::text AS kind, billing_status::text AS billing_status, workspaces::bigint AS workspaces,
	created_since::bigint AS created_since, trials_ending::bigint AS trials_ending
FROM platform_workspace_counts(sqlc.arg(since)::timestamptz, sqlc.arg(until)::timestamptz);

-- name: PlatformTenantNames :many
SELECT id::uuid AS id, name::text AS name, kind::text AS kind
FROM platform_tenant_names(sqlc.arg(ids)::uuid[]);

-- sqlc cannot tell that a function's result may hold nulls, so each time
-- that may be missing comes with a flag saying whether it is set.

-- name: PlatformWorkspaces :many
SELECT id::uuid AS id, name::text AS name, slug::text AS slug, kind::text AS kind,
	billing_status::text AS billing_status, (trial_ends_at IS NOT NULL)::boolean AS has_trial_ends, coalesce(trial_ends_at, 'epoch')::timestamptz AS trial_ends_at,
	(grace_ends_at IS NOT NULL)::boolean AS has_grace_ends, coalesce(grace_ends_at, 'epoch')::timestamptz AS grace_ends_at,
	(suspended_at IS NOT NULL)::boolean AS has_suspended, coalesce(suspended_at, 'epoch')::timestamptz AS suspended_at, created_at::timestamptz AS created_at, members::bigint AS members
FROM platform_workspaces(sqlc.narg(query)::text, sqlc.narg(kind)::text, sqlc.narg(billing)::text,
	sqlc.narg(suspended)::boolean, sqlc.narg(after)::uuid, sqlc.arg(row_limit)::integer);

-- name: PlatformWorkspace :one
SELECT id::uuid AS id, name::text AS name, slug::text AS slug, kind::text AS kind, time_zone::text AS time_zone,
	billing_status::text AS billing_status, (trial_ends_at IS NOT NULL)::boolean AS has_trial_ends, coalesce(trial_ends_at, 'epoch')::timestamptz AS trial_ends_at,
	(grace_ends_at IS NOT NULL)::boolean AS has_grace_ends, coalesce(grace_ends_at, 'epoch')::timestamptz AS grace_ends_at, (suspended_at IS NOT NULL)::boolean AS has_suspended, coalesce(suspended_at, 'epoch')::timestamptz AS suspended_at,
	created_at::timestamptz AS created_at, owners::bigint AS owners, admins::bigint AS admins,
	staff::bigint AS staff, volunteers::bigint AS volunteers, owner_ids::uuid[] AS owner_ids
FROM platform_workspace(sqlc.arg(tenant_id)::uuid);

-- name: SetTenantSuspended :one
SELECT found::boolean AS found, changed::boolean AS changed
FROM set_tenant_suspended(sqlc.arg(tenant_id)::uuid, sqlc.arg(suspended)::boolean);

-- name: PlatformAccountWorkspaces :many
SELECT tenant_id::uuid AS tenant_id, name::text AS name, kind::text AS kind, member_id::uuid AS member_id,
	role::text AS role, status::text AS status, sole_owner::boolean AS sole_owner, joined_at::timestamptz AS joined_at
FROM platform_account_workspaces(sqlc.arg(user_id)::uuid);

-- name: PlatformAccountCreations :many
SELECT tenant_id::uuid AS tenant_id, name::text AS name, kind::text AS kind, trial::boolean AS trial,
	created_at::timestamptz AS created_at
FROM platform_account_creations(sqlc.arg(user_id)::uuid);

-- name: IsPlatformAdmin :one
SELECT is_platform_admin()::boolean AS admin;
