-- Ask Writ's queries (decision 0102). They run inside database.WithTenant:
-- row-level security keeps them to the caller's own conversations in one
-- tenant.

-- name: CreateAskConversation :one
INSERT INTO ask_conversations (tenant_id, user_id) VALUES (current_tenant_id(), current_user_id())
RETURNING *;

-- GetAskConversationForUpdate locks a conversation, so its questions are
-- asked one at a time.
-- name: GetAskConversationForUpdate :one
SELECT * FROM ask_conversations WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: GetAskConversation :one
SELECT * FROM ask_conversations WHERE id = sqlc.arg(id);

-- ListAskConversations is one page of the caller's conversations, newest
-- first, each with its first question.
-- name: ListAskConversations :many
SELECT c.id, c.created_at, m.question
FROM ask_conversations c
JOIN LATERAL (SELECT question FROM ask_messages WHERE conversation_id = c.id ORDER BY id LIMIT 1) m ON true
WHERE (sqlc.narg(before)::uuid IS NULL OR c.id < sqlc.narg(before)::uuid)
ORDER BY c.id DESC
LIMIT sqlc.arg(page_size);

-- name: CreateAskMessage :one
INSERT INTO ask_messages (tenant_id, user_id, conversation_id, question)
VALUES (current_tenant_id(), current_user_id(), sqlc.arg(conversation_id), sqlc.arg(question))
RETURNING *;

-- name: ListAskMessages :many
SELECT * FROM ask_messages WHERE conversation_id = sqlc.arg(conversation_id) ORDER BY id;

-- CountAskMessagesSince counts the caller's questions in this workspace.
-- name: CountAskMessagesSince :one
SELECT count(*) FROM ask_messages WHERE created_at >= sqlc.arg(since);

-- SetAskSteps shows how far an answer has got.
-- name: SetAskSteps :exec
UPDATE ask_messages SET steps = sqlc.arg(steps) WHERE id = sqlc.arg(id) AND status = 'pending';

-- FinishAskMessage ends a question still being worked on; no row means it
-- was ended already.
-- name: FinishAskMessage :execrows
UPDATE ask_messages SET status = sqlc.arg(status), answer = sqlc.arg(answer), steps = sqlc.arg(steps),
	records = sqlc.arg(records), answered_at = sqlc.arg(answered_at)
WHERE id = sqlc.arg(id) AND status = 'pending';

-- AddAskPeople remembers whose records a conversation used.
-- name: AddAskPeople :exec
UPDATE ask_conversations SET person_ids = ARRAY(SELECT DISTINCT unnest(person_ids || sqlc.arg(person_ids)::uuid[]))
WHERE id = sqlc.arg(id);
