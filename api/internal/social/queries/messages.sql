-- ListMessages returns one page of a conversation's messages, newest
-- first. The cursor is the id of the last message on the page before:
-- when a message was sent never changes.
-- name: ListMessages :many
SELECT m.* FROM social_messages m
WHERE m.thread_id = sqlc.arg(thread_id)
	AND (sqlc.narg(after)::uuid IS NULL OR (m.occurred_at, m.id) < (
		SELECT c.occurred_at, c.id FROM social_messages c WHERE c.id = sqlc.narg(after)::uuid))
ORDER BY m.occurred_at DESC, m.id DESC
LIMIT sqlc.arg(page_size);

-- MessageInThread is whether a cursor names one of this conversation's
-- messages.
-- name: MessageInThread :one
SELECT EXISTS (SELECT 1 FROM social_messages WHERE id = sqlc.arg(id) AND thread_id = sqlc.arg(thread_id));

-- AddReceived records a message from Meta, once.
-- name: AddReceived :one
INSERT INTO social_messages (tenant_id, thread_id, account_id, direction, external_id, text, attachments, status,
	occurred_at)
VALUES (current_tenant_id(), sqlc.arg(thread_id), sqlc.arg(account_id), sqlc.arg(direction), sqlc.arg(external_id),
	sqlc.narg(text), sqlc.arg(attachments)::text[], sqlc.arg(status), sqlc.arg(occurred_at))
ON CONFLICT (account_id, external_id) DO NOTHING
RETURNING id;

-- MatchEcho finds the reply an echo from Meta is of, before the worker has
-- recorded Meta's id for it: the oldest one being sent, with the same text.
-- An echo of a message already recorded matches nothing.
-- name: MatchEcho :one
UPDATE social_messages SET status = 'sent', external_id = sqlc.arg(external_id)::text
WHERE id = (
	SELECT m.id FROM social_messages m
	WHERE m.thread_id = sqlc.arg(thread_id) AND m.direction = 'out' AND m.status = 'sending'
		AND m.external_id IS NULL AND m.text = sqlc.arg(text)::text
	ORDER BY m.created_at, m.id LIMIT 1
	FOR UPDATE)
	AND NOT EXISTS (SELECT 1 FROM social_messages o
		WHERE o.account_id = sqlc.arg(account_id) AND o.external_id = sqlc.arg(external_id)::text)
RETURNING id;

-- ForgetUnsent clears a message the person took back (Instagram's
-- unsend).
-- name: ForgetUnsent :execrows
UPDATE social_messages SET text = NULL, attachments = '{}'
WHERE account_id = sqlc.arg(account_id) AND external_id = sqlc.arg(external_id) AND direction = 'in';

-- name: AddReply :one
INSERT INTO social_messages (tenant_id, thread_id, account_id, direction, text, status, sent_by, occurred_at)
VALUES (current_tenant_id(), sqlc.arg(thread_id), sqlc.arg(account_id), 'out', sqlc.arg(text), 'queued',
	sqlc.arg(sent_by), now())
RETURNING *;

-- name: GetMessageForUpdate :one
SELECT * FROM social_messages WHERE id = $1 FOR UPDATE;

-- name: MarkSending :exec
UPDATE social_messages SET status = 'sending' WHERE id = $1;

-- RequeueReply puts back a reply Meta asked Writ to send later, unsent.
-- name: RequeueReply :exec
UPDATE social_messages SET status = 'queued' WHERE id = $1 AND status = 'sending';

-- MarkFailed leaves alone a reply an echo has shown was sent.
-- name: MarkFailed :exec
UPDATE social_messages SET status = 'failed', failure = sqlc.arg(failure)
WHERE id = sqlc.arg(id) AND status IN ('queued', 'sending');

-- MarkSent records that a reply went, with Meta's id unless an echo got
-- there first or another message has it.
-- name: MarkSent :exec
UPDATE social_messages m SET status = 'sent', failure = NULL,
	external_id = coalesce(m.external_id, CASE WHEN EXISTS (
		SELECT 1 FROM social_messages o WHERE o.account_id = m.account_id AND o.external_id = sqlc.arg(external_id)::text)
		THEN NULL ELSE sqlc.arg(external_id)::text END)
WHERE m.id = sqlc.arg(id);
