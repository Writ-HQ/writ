-- Platform administrators' views of accounts (decision 0075). Each runs
-- inside database.WithUser; the functions check the caller (migration
-- 00085).

-- name: PlatformAccountCounts :one
SELECT accounts::bigint AS accounts, locked::bigint AS locked, admins::bigint AS admins,
	created_since::bigint AS created_since
FROM platform_account_counts(sqlc.arg(since)::timestamptz);

-- name: PlatformUserNames :many
SELECT id::uuid AS id, display_name::text AS display_name, email::text AS email
FROM platform_user_names(sqlc.arg(ids)::uuid[]);

-- sqlc cannot tell that a function's result may hold nulls, so each time
-- that may be missing comes with a flag saying whether it is set
-- (migration 00087).

-- name: PlatformAccounts :many
SELECT id::uuid AS id, display_name::text AS display_name, email::text AS email, locale::text AS locale,
	platform_admin::boolean AS platform_admin,
	(disabled_at IS NOT NULL)::boolean AS has_disabled, coalesce(disabled_at, 'epoch')::timestamptz AS disabled_at,
	(closed_at IS NOT NULL)::boolean AS has_closed, coalesce(closed_at, 'epoch')::timestamptz AS closed_at,
	created_at::timestamptz AS created_at, workspaces::bigint AS workspaces
FROM platform_accounts(sqlc.narg(query)::text, sqlc.narg(status)::text, sqlc.narg(admin)::boolean,
	sqlc.narg(no_workspace)::boolean, sqlc.narg(after)::uuid, sqlc.arg(row_limit)::integer);

-- name: PlatformAccount :one
SELECT id::uuid AS id, display_name::text AS display_name, email::text AS email, locale::text AS locale,
	platform_admin::boolean AS platform_admin,
	(disabled_at IS NOT NULL)::boolean AS has_disabled, coalesce(disabled_at, 'epoch')::timestamptz AS disabled_at,
	(closed_at IS NOT NULL)::boolean AS has_closed, coalesce(closed_at, 'epoch')::timestamptz AS closed_at,
	created_at::timestamptz AS created_at, external_auth_id::text AS external_auth_id
FROM platform_account(sqlc.arg(user_id)::uuid);

-- name: PlatformAccountEvents :many
SELECT id::uuid AS id, event_type::text AS event_type, metadata::jsonb AS metadata, created_at::timestamptz AS created_at
FROM platform_account_events(sqlc.arg(user_id)::uuid, sqlc.arg(row_limit)::integer);

-- name: PlatformAccountTerms :many
SELECT version::text AS version, accepted_at::timestamptz AS accepted_at
FROM platform_account_terms(sqlc.arg(user_id)::uuid);

-- name: SetAccountLocked :one
SELECT found::boolean AS found, changed::boolean AS changed
FROM set_account_locked(sqlc.arg(user_id)::uuid, sqlc.arg(locked)::boolean, sqlc.arg(reason)::text);

-- name: CloseAccount :one
SELECT close_account(sqlc.arg(user_id)::uuid, sqlc.arg(reason)::text)::text AS result;
