-- name: ListAccounts :many
SELECT * FROM social_accounts
WHERE (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id > sqlc.arg(after)::uuid)
ORDER BY id
LIMIT sqlc.arg(page_size);

-- name: GetAccount :one
SELECT * FROM social_accounts WHERE id = $1;

-- name: GetAccountByExternalID :one
SELECT * FROM social_accounts WHERE platform = $1 AND external_id = $2 FOR UPDATE;

-- name: CreateAccount :one
INSERT INTO social_accounts (tenant_id, platform, external_id, name, access_token, connected_by, linked_page_id)
VALUES (current_tenant_id(), sqlc.arg(platform), sqlc.arg(external_id), sqlc.arg(name), sqlc.arg(access_token),
	sqlc.arg(connected_by), sqlc.narg(linked_page_id))
RETURNING *;

-- ReconnectAccount connects an account again, or with a new token.
-- name: ReconnectAccount :one
UPDATE social_accounts SET status = 'connected', name = sqlc.arg(name), access_token = sqlc.arg(access_token),
	connected_by = sqlc.arg(connected_by), connected_at = now(), disconnected_at = NULL,
	linked_page_id = sqlc.narg(linked_page_id), needs_reconnect_since = NULL
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DisconnectAccount :one
UPDATE social_accounts SET status = 'disconnected', access_token = NULL, disconnected_at = now(),
	needs_reconnect_since = NULL
WHERE id = $1 AND status = 'connected'
RETURNING *;

-- MarkNeedsReconnect records that Meta no longer accepts a connected
-- account's token, keeping the first time it said so. It reports whether
-- the mark is new.
-- name: MarkNeedsReconnect :execrows
UPDATE social_accounts SET needs_reconnect_since = now()
WHERE id = $1 AND status = 'connected' AND needs_reconnect_since IS NULL;

-- FindAccount finds a connected account by Meta's id, in any tenant
-- (migration 00026). It runs with no tenant set.
-- name: FindAccount :one
SELECT f.tenant_id::uuid AS tenant_id, f.account_id::uuid AS account_id
FROM find_social_account(sqlc.arg(platform)::text, sqlc.arg(external_id)::text) AS f;

-- PageInUse reports whether a Facebook Page, or an Instagram account
-- linked to it, is connected in any tenant (migration 00028). It runs with
-- no tenant set.
-- name: PageInUse :one
SELECT social_page_in_use(sqlc.arg(page_id)::text)::boolean AS in_use;
