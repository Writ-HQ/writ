-- mailboxes is tenant-scoped. Every query here runs inside
-- database.WithTenant or database.WithSystem for one tenant, or
-- database.WithPurge, and names the user whose mailbox it is: nobody
-- sees or sends from another person's mailbox.

-- GetMailbox is a person's live mailbox.
-- name: GetMailbox :one
SELECT * FROM mailboxes WHERE user_id = sqlc.arg(user_id) AND deleted_at IS NULL;

-- GetMailboxForUpdate is a person's live mailbox, locked.
-- name: GetMailboxForUpdate :one
SELECT * FROM mailboxes WHERE user_id = sqlc.arg(user_id) AND deleted_at IS NULL FOR UPDATE;

-- DisconnectMailbox forgets a person's live mailbox's password and marks
-- it deleted. It returns the mailbox's id.
-- name: DisconnectMailbox :one
UPDATE mailboxes SET deleted_at = now(), password_sealed = NULL
WHERE user_id = sqlc.arg(user_id) AND deleted_at IS NULL
RETURNING id;

-- name: CreateMailbox :one
INSERT INTO mailboxes (id, tenant_id, user_id, address, display_name, host, port, username, password_sealed, verified_at)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.arg(user_id), sqlc.arg(address), sqlc.arg(display_name), sqlc.arg(host),
	sqlc.arg(port), sqlc.arg(username), sqlc.arg(password_sealed), sqlc.arg(verified_at))
RETURNING *;

-- TakeSend counts one email against a mailbox's daily limit on day, if
-- it works and is under the limit. No row means it may not send now.
-- name: TakeSend :one
UPDATE mailboxes SET
	sent_count = CASE WHEN sent_day = sqlc.arg(day)::date THEN sent_count + 1 ELSE 1 END,
	sent_day = sqlc.arg(day)::date,
	last_used_at = now()
WHERE id = sqlc.arg(id) AND deleted_at IS NULL AND needs_reconnect_since IS NULL
	AND (sent_day IS DISTINCT FROM sqlc.arg(day)::date OR sent_count < sqlc.arg(daily_limit)::integer)
RETURNING *;

-- GiveSendBack returns a send TakeSend counted, for one that did not go.
-- name: GiveSendBack :exec
UPDATE mailboxes SET sent_count = sent_count - 1
WHERE id = sqlc.arg(id) AND sent_day = sqlc.arg(day)::date AND sent_count > 0;

-- MarkNeedsReconnect records that the provider refused the password. It
-- returns the mailbox only the first time.
-- name: MarkNeedsReconnect :one
UPDATE mailboxes SET needs_reconnect_since = now()
WHERE id = sqlc.arg(id) AND deleted_at IS NULL AND needs_reconnect_since IS NULL
RETURNING *;

-- PurgeMailboxes removes mailboxes disconnected before before.
-- name: PurgeMailboxes :execrows
DELETE FROM mailboxes WHERE deleted_at < sqlc.arg(before);

-- LockMailbox holds a person's mailbox in the tenant for the
-- transaction, so two connections at once cannot both save one.
-- name: LockMailbox :exec
SELECT pg_advisory_xact_lock(hashtextextended('mailboxes:' || current_tenant_id()::text || ':' || sqlc.arg(user_id)::uuid::text, 0));

-- name: CurrentTenant :one
SELECT current_tenant_id()::uuid;
