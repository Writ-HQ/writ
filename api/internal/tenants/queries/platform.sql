-- Platform administrators' views of workspaces (decision 0075). Each runs
-- inside database.WithUser; the functions check the caller (migration
-- 00085).

-- name: PlatformWorkspaceCounts :many
SELECT kind::text AS kind, billing_status::text AS billing_status, workspaces::bigint AS workspaces,
	created_since::bigint AS created_since, trials_ending::bigint AS trials_ending
FROM platform_workspace_counts(sqlc.arg(since)::timestamptz, sqlc.arg(until)::timestamptz);

-- name: PlatformTenantNames :many
SELECT id::uuid AS id, name::text AS name, kind::text AS kind
FROM platform_tenant_names(sqlc.arg(ids)::uuid[]);
