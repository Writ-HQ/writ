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
