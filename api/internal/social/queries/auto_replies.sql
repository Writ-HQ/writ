-- Auto-replies (migration 00044, decision 0041).

-- name: GetAutoReplies :one
SELECT * FROM social_auto_replies WHERE account_id = $1;

-- SetAutoReplies saves an account's auto-replies, making the row the
-- first time.
-- name: SetAutoReplies :one
INSERT INTO social_auto_replies (tenant_id, account_id, instant_on, instant_en, instant_fr, away_on, away_en, away_fr,
	days, opens, closes, updated_by)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.arg(instant_on), sqlc.arg(instant_en), sqlc.arg(instant_fr),
	sqlc.arg(away_on), sqlc.arg(away_en), sqlc.arg(away_fr), sqlc.arg(days)::smallint[], sqlc.arg(opens), sqlc.arg(closes),
	sqlc.arg(updated_by))
ON CONFLICT (account_id) DO UPDATE SET instant_on = EXCLUDED.instant_on, instant_en = EXCLUDED.instant_en,
	instant_fr = EXCLUDED.instant_fr, away_on = EXCLUDED.away_on, away_en = EXCLUDED.away_en, away_fr = EXCLUDED.away_fr,
	days = EXCLUDED.days, opens = EXCLUDED.opens, closes = EXCLUDED.closes, updated_by = EXCLUDED.updated_by
RETURNING *;

-- AddAutoReply queues an auto-reply in a conversation: written by no one
-- on the team. It is timed after every message already in the
-- conversation: the message it answers carries the time Meta gave it, by
-- Meta's clock, which may be ahead of this transaction's now(), and a
-- reply listed before what it answers would read backwards.
-- name: AddAutoReply :one
INSERT INTO social_messages (tenant_id, thread_id, account_id, direction, text, status, auto_reply, occurred_at)
VALUES (current_tenant_id(), sqlc.arg(thread_id), sqlc.arg(account_id), 'out', sqlc.arg(text), 'queued',
	sqlc.arg(auto_reply), GREATEST(now(), (
		SELECT max(m.occurred_at) + interval '1 millisecond' FROM social_messages m WHERE m.thread_id = sqlc.arg(thread_id))))
RETURNING *;

-- NoteAutoReplied records an auto-reply in its conversation. Unlike a
-- team member's reply, it leaves the conversation unread: someone still
-- has to answer.
-- name: NoteAutoReplied :exec
UPDATE social_threads SET last_message_at = greatest(last_message_at, sqlc.arg(at)), auto_replied_at = sqlc.arg(at)
WHERE id = sqlc.arg(id);
