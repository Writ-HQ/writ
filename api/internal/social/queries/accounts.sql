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

-- MarkNeedsReconnect records that Meta no longer accepts the token an
-- account was connected with at connected_at, keeping the first time it
-- said so. An account connected again since has a new token, and is left
-- alone. An Instagram account uses its Page's token (Graph.Connect), so
-- the Page and the Instagram accounts linked to it that were connected
-- with that token (in the same connect, so at the same connected_at) are
-- marked together. It returns the accounts newly marked.
-- name: MarkNeedsReconnect :many
WITH failed AS (
	SELECT CASE WHEN platform = 'facebook' THEN external_id ELSE linked_page_id END AS page_id
	FROM social_accounts
	WHERE id = sqlc.arg(id) AND status = 'connected' AND connected_at = sqlc.arg(connected_at)
)
UPDATE social_accounts a SET needs_reconnect_since = now()
FROM failed f
WHERE a.status = 'connected' AND a.needs_reconnect_since IS NULL AND a.connected_at = sqlc.arg(connected_at)
	AND (a.id = sqlc.arg(id)
		OR (a.platform = 'facebook' AND a.external_id = f.page_id)
		OR (a.platform = 'instagram' AND a.linked_page_id = f.page_id))
RETURNING a.id;

-- ClearNeedsReconnect removes the mark when Meta accepted the token an
-- account was connected with at connected_at, from it and from the
-- accounts sharing that token (see MarkNeedsReconnect).
-- name: ClearNeedsReconnect :exec
WITH worked AS (
	SELECT CASE WHEN platform = 'facebook' THEN external_id ELSE linked_page_id END AS page_id
	FROM social_accounts
	WHERE id = sqlc.arg(id) AND status = 'connected' AND connected_at = sqlc.arg(connected_at)
)
UPDATE social_accounts a SET needs_reconnect_since = NULL
FROM worked w
WHERE a.needs_reconnect_since IS NOT NULL AND a.connected_at = sqlc.arg(connected_at)
	AND (a.id = sqlc.arg(id)
		OR (a.platform = 'facebook' AND a.external_id = w.page_id)
		OR (a.platform = 'instagram' AND a.linked_page_id = w.page_id));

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

-- StartHistoryImport asks for a Facebook Page's earlier conversations to
-- be imported (decision 0039), unless they were, or are being, or another
-- workspace had the Page first. It returns the account if the import is
-- to be queued.
-- name: StartHistoryImport :one
UPDATE social_accounts SET history_import = 'pending'
WHERE id = $1 AND platform = 'facebook' AND status = 'connected'
	AND (history_import IS NULL OR history_import = 'failed')
RETURNING *;

-- NoteHistoryProgress adds what one conversation of the import brought.
-- name: NoteHistoryProgress :exec
UPDATE social_accounts SET history_conversations = history_conversations + sqlc.arg(conversations)::integer,
	history_messages = history_messages + sqlc.arg(messages)::integer
WHERE id = sqlc.arg(id);

-- FinishHistoryImport records how the import ended: done, failed or
-- skipped. It returns nothing if the import was not pending.
-- name: FinishHistoryImport :one
UPDATE social_accounts SET history_import = sqlc.arg(outcome)::text,
	history_imported_at = CASE WHEN sqlc.arg(outcome)::text = 'done' THEN now() END
WHERE id = sqlc.arg(id) AND history_import = 'pending'
RETURNING history_conversations, history_messages;

-- AccountHeldElsewhere is whether another tenant has ever had the account
-- (migration 00043).
-- name: AccountHeldElsewhere :one
SELECT social_account_held_elsewhere(sqlc.arg(platform)::text, sqlc.arg(external_id)::text,
	sqlc.arg(tenant_id)::uuid)::boolean AS elsewhere;
