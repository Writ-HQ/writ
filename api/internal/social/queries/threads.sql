-- ListThreads returns one page of the inbox, the latest message first,
-- with each thread's platform and account name and the start of its last
-- message or comment with text ("" if none). kind keeps conversations
-- (messages) or comment threads (comments). The cursor carries the last thread's
-- id and last_message_at as they were when its page was read: a new
-- message moves a conversation to the top, and the next page still starts
-- where the previous one ended.
-- name: ListThreads :many
SELECT t.*, a.platform, a.name AS account_name,
	coalesce(CASE WHEN t.kind = 'messages' THEN
		(SELECT left(m.text, 200) FROM social_messages m
		 WHERE m.thread_id = t.id AND m.text IS NOT NULL
		 ORDER BY m.occurred_at DESC, m.id DESC LIMIT 1)
	ELSE
		(SELECT left(c.text, 200) FROM social_comments c
		 WHERE c.thread_id = t.id AND c.text IS NOT NULL
		 ORDER BY c.occurred_at DESC, c.id DESC LIMIT 1)
	END, '')::text AS preview
FROM social_threads t
JOIN social_accounts a ON a.id = t.account_id
WHERE t.deleted_at IS NULL
	AND (sqlc.narg(status)::text IS NULL OR t.status = sqlc.narg(status)::text)
	AND (sqlc.narg(account_id)::uuid IS NULL OR t.account_id = sqlc.narg(account_id)::uuid)
	AND (sqlc.narg(person_id)::uuid IS NULL OR t.person_id = sqlc.narg(person_id)::uuid)
	AND (sqlc.narg(unread)::boolean IS NULL OR t.unread = sqlc.narg(unread)::boolean)
	AND (sqlc.narg(kind)::text IS NULL OR t.kind = sqlc.narg(kind)::text)
	AND (sqlc.narg(after_id)::uuid IS NULL OR (t.last_message_at, t.id) < (sqlc.arg(after_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY t.last_message_at DESC, t.id DESC
LIMIT sqlc.arg(page_size);

-- name: GetThread :one
SELECT t.*, a.platform, a.name AS account_name,
	coalesce(CASE WHEN t.kind = 'messages' THEN
		(SELECT left(m.text, 200) FROM social_messages m
		 WHERE m.thread_id = t.id AND m.text IS NOT NULL
		 ORDER BY m.occurred_at DESC, m.id DESC LIMIT 1)
	ELSE
		(SELECT left(c.text, 200) FROM social_comments c
		 WHERE c.thread_id = t.id AND c.text IS NOT NULL
		 ORDER BY c.occurred_at DESC, c.id DESC LIMIT 1)
	END, '')::text AS preview
FROM social_threads t
JOIN social_accounts a ON a.id = t.account_id
WHERE t.id = $1 AND t.deleted_at IS NULL;

-- CountUnreadOpen is the number beside Inbox: open conversations and
-- comment threads that are unread, on accounts still connected (nobody
-- can reply on the others), by kind.
-- name: CountUnreadOpen :many
SELECT t.kind, count(*) AS unread FROM social_threads t
JOIN social_accounts a ON a.id = t.account_id
WHERE t.deleted_at IS NULL AND t.status = 'open' AND t.unread AND a.status = 'connected'
GROUP BY t.kind;

-- name: GetThreadForUpdate :one
SELECT * FROM social_threads WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- GetAnyThread returns a conversation even if it was deleted.
-- name: GetAnyThread :one
SELECT * FROM social_threads WHERE id = $1;

-- ThreadEverExisted is whether a cursor names one of the tenant's
-- conversations, deleted or not.
-- name: ThreadEverExisted :one
SELECT EXISTS (SELECT 1 FROM social_threads WHERE id = $1);

-- name: UpdateThread :exec
UPDATE social_threads SET status = sqlc.arg(status), unread = sqlc.arg(unread), person_id = sqlc.narg(person_id)
WHERE id = sqlc.arg(id);

-- name: DeleteThread :execrows
UPDATE social_threads SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- StartThread makes a conversation with someone, unless there is one.
-- name: StartThread :one
INSERT INTO social_threads (tenant_id, account_id, participant_id, last_message_at)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.arg(participant_id), sqlc.arg(at))
ON CONFLICT (account_id, participant_id) WHERE deleted_at IS NULL AND kind = 'messages' DO NOTHING
RETURNING id;

-- name: FindThreadForUpdate :one
SELECT * FROM social_threads
WHERE account_id = sqlc.arg(account_id) AND participant_id = sqlc.arg(participant_id) AND deleted_at IS NULL
	AND kind = 'messages'
FOR UPDATE;

-- A message from the person opens the conversation again and marks it
-- unread.
-- name: NoteInbound :exec
UPDATE social_threads SET last_message_at = greatest(last_message_at, sqlc.arg(at)),
	last_inbound_at = greatest(coalesce(last_inbound_at, sqlc.arg(at)), sqlc.arg(at)),
	status = 'open', unread = true
WHERE id = sqlc.arg(id);

-- name: NoteOutbound :exec
UPDATE social_threads SET last_message_at = greatest(last_message_at, sqlc.arg(at))
WHERE id = sqlc.arg(id);

-- name: NoteReply :exec
UPDATE social_threads SET last_message_at = greatest(last_message_at, sqlc.arg(at)), unread = false
WHERE id = sqlc.arg(id);

-- name: SetParticipantName :exec
UPDATE social_threads SET participant_name = sqlc.arg(name) WHERE id = sqlc.arg(id) AND participant_name IS NULL;

-- MoveThreads links one person's conversations to another, when two
-- records are merged.
-- name: MoveThreads :exec
UPDATE social_threads SET person_id = sqlc.arg(to_person) WHERE person_id = sqlc.arg(from_person);

-- StartCommentThread makes the thread of someone's comments on a post,
-- unless there is one.
-- name: StartCommentThread :one
INSERT INTO social_threads (tenant_id, account_id, kind, post_external_id, post_url, participant_id, participant_name,
	last_message_at)
VALUES (current_tenant_id(), sqlc.arg(account_id), 'comments', sqlc.arg(post_external_id), sqlc.narg(post_url),
	sqlc.arg(participant_id), sqlc.narg(participant_name), sqlc.arg(at))
ON CONFLICT (account_id, post_external_id, participant_id) WHERE deleted_at IS NULL AND kind = 'comments' DO NOTHING
RETURNING id;

-- name: FindCommentThreadForUpdate :one
SELECT * FROM social_threads
WHERE account_id = sqlc.arg(account_id) AND post_external_id = sqlc.arg(post_external_id)
	AND participant_id = sqlc.arg(participant_id) AND deleted_at IS NULL AND kind = 'comments'
FOR UPDATE;

-- A comment from the person, or a change to one, opens the thread again
-- and marks it unread; Meta's name and the post's address fill in what
-- is missing.
-- name: NoteComment :exec
UPDATE social_threads SET last_message_at = greatest(last_message_at, sqlc.arg(at)), status = 'open', unread = true,
	participant_name = coalesce(participant_name, sqlc.narg(participant_name)),
	post_url = coalesce(post_url, sqlc.narg(post_url))
WHERE id = sqlc.arg(id);

-- ThreadKind is whether a thread is a conversation or comments.
-- name: ThreadKind :one
SELECT kind FROM social_threads WHERE id = $1 AND deleted_at IS NULL;

-- FindThreadForImport returns the conversation with someone, the one not
-- deleted first; a deleted one tells the import to leave them alone.
-- name: FindThreadForImport :one
SELECT id, history_imported_at, deleted_at FROM social_threads
WHERE account_id = sqlc.arg(account_id) AND participant_id = sqlc.arg(participant_id) AND kind = 'messages'
ORDER BY (deleted_at IS NULL) DESC, created_at DESC, id DESC
LIMIT 1;

-- NoteImported records that the import brought a conversation's history:
-- its last message, and the person's last message, move on if the
-- history has later ones. Whether it is open or unread is left alone.
-- name: NoteImported :exec
UPDATE social_threads SET last_message_at = greatest(last_message_at, sqlc.arg(last_at)),
	last_inbound_at = CASE WHEN sqlc.narg(last_inbound_at)::timestamptz IS NULL THEN last_inbound_at
		ELSE greatest(coalesce(last_inbound_at, sqlc.narg(last_inbound_at)::timestamptz),
			sqlc.narg(last_inbound_at)::timestamptz) END,
	history_imported_at = now()
WHERE id = sqlc.arg(id);

-- TriageImported sets where a conversation the import started is in the
-- team's work (decision 0039).
-- name: TriageImported :exec
UPDATE social_threads SET status = sqlc.arg(status), unread = sqlc.arg(unread) WHERE id = sqlc.arg(id);
