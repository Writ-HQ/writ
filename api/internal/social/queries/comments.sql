-- ListComments returns one page of a comment thread, newest first. The
-- cursor is the id of the last comment on the page before.
-- name: ListComments :many
SELECT c.* FROM social_comments c
WHERE c.thread_id = sqlc.arg(thread_id)
	AND (sqlc.narg(after)::uuid IS NULL OR (c.occurred_at, c.id) < (
		SELECT p.occurred_at, p.id FROM social_comments p WHERE p.id = sqlc.narg(after)::uuid))
ORDER BY c.occurred_at DESC, c.id DESC
LIMIT sqlc.arg(page_size);

-- CommentInThread is whether a cursor names one of this thread's
-- comments.
-- name: CommentInThread :one
SELECT EXISTS (SELECT 1 FROM social_comments WHERE id = sqlc.arg(id) AND thread_id = sqlc.arg(thread_id));

-- AddComment records a comment from Meta, once.
-- name: AddComment :one
INSERT INTO social_comments (tenant_id, thread_id, account_id, direction, external_id, parent_external_id, reply_to,
	text, status, occurred_at)
VALUES (current_tenant_id(), sqlc.arg(thread_id), sqlc.arg(account_id), sqlc.arg(direction), sqlc.arg(external_id),
	sqlc.narg(parent_external_id), sqlc.narg(reply_to), sqlc.narg(text), sqlc.arg(status), sqlc.arg(occurred_at))
ON CONFLICT (account_id, external_id) DO NOTHING
RETURNING id;

-- name: FindCommentForUpdate :one
SELECT * FROM social_comments
WHERE account_id = sqlc.arg(account_id) AND external_id = sqlc.arg(external_id)
FOR UPDATE;

-- name: GetCommentForUpdate :one
SELECT * FROM social_comments WHERE id = $1 FOR UPDATE;

-- EditComment takes the new text of a comment its author changed on Meta.
-- name: EditComment :exec
UPDATE social_comments SET text = sqlc.narg(text), edited_at = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND removed_at IS NULL;

-- RemoveComment forgets a comment removed on Meta: its text goes, the
-- row stays as the record that there was one.
-- name: RemoveComment :exec
UPDATE social_comments SET text = NULL, removed_at = coalesce(removed_at, sqlc.arg(at)), moderation = NULL
WHERE id = sqlc.arg(id);

-- SetCommentHidden records that a comment was hidden or shown on Meta.
-- name: SetCommentHidden :exec
UPDATE social_comments SET hidden = sqlc.arg(hidden) WHERE id = sqlc.arg(id);

-- MatchCommentEcho finds the reply a comment by the Page is, before the
-- worker has recorded Meta's id for it: the oldest one of the account
-- being sent, with the same text. Instagram may file a reply under the
-- top comment, so it is looked for across the account's threads.
-- name: MatchCommentEcho :one
UPDATE social_comments SET status = 'sent', external_id = sqlc.arg(external_id)::text
WHERE id = (
	SELECT c.id FROM social_comments c
	WHERE c.account_id = sqlc.arg(account_id) AND c.direction = 'out' AND c.status = 'sending'
		AND c.external_id IS NULL AND c.text = sqlc.arg(text)::text
	ORDER BY c.created_at, c.id LIMIT 1
	FOR UPDATE)
	AND NOT EXISTS (SELECT 1 FROM social_comments o
		WHERE o.account_id = sqlc.arg(account_id) AND o.external_id = sqlc.arg(external_id)::text)
RETURNING thread_id;

-- name: AddCommentReply :one
INSERT INTO social_comments (tenant_id, thread_id, account_id, direction, reply_to, text, status, sent_by, occurred_at)
VALUES (current_tenant_id(), sqlc.arg(thread_id), sqlc.arg(account_id), 'out', sqlc.arg(reply_to), sqlc.arg(text),
	'queued', sqlc.arg(sent_by), now())
RETURNING *;

-- name: MarkCommentSending :exec
UPDATE social_comments SET status = 'sending' WHERE id = $1;

-- RequeueCommentReply puts back a reply Meta asked Writ to send later.
-- name: RequeueCommentReply :exec
UPDATE social_comments SET status = 'queued' WHERE id = $1 AND status = 'sending';

-- MarkCommentFailed leaves alone a reply Meta has shown was sent.
-- name: MarkCommentFailed :exec
UPDATE social_comments SET status = 'failed', failure = sqlc.arg(failure)
WHERE id = sqlc.arg(id) AND status IN ('queued', 'sending');

-- MarkCommentSent records that a reply went, with Meta's id unless the
-- Page's own comment got there first or another comment has it.
-- name: MarkCommentSent :exec
UPDATE social_comments c SET status = 'sent', failure = NULL,
	external_id = coalesce(c.external_id, CASE WHEN EXISTS (
		SELECT 1 FROM social_comments o WHERE o.account_id = c.account_id AND o.external_id = sqlc.arg(external_id)::text)
		THEN NULL ELSE sqlc.arg(external_id)::text END)
WHERE c.id = sqlc.arg(id);

-- RequestModeration asks for a comment to be hidden, shown or deleted on
-- Meta; the worker does it.
-- name: RequestModeration :exec
UPDATE social_comments SET moderation = sqlc.arg(moderation), moderation_failure = NULL, moderated_by = sqlc.arg(moderated_by)
WHERE id = sqlc.arg(id);

-- FinishModeration records that Meta did what was asked, if it is still
-- what is asked.
-- name: FinishModeration :execrows
UPDATE social_comments SET moderation = NULL, moderation_failure = NULL,
	hidden = CASE sqlc.arg(moderation)::text WHEN 'hide' THEN true WHEN 'unhide' THEN false ELSE hidden END,
	text = CASE sqlc.arg(moderation)::text WHEN 'delete' THEN NULL ELSE text END,
	removed_at = CASE sqlc.arg(moderation)::text WHEN 'delete' THEN coalesce(removed_at, now()) ELSE removed_at END
WHERE id = sqlc.arg(id) AND moderation = sqlc.arg(moderation)::text;

-- FailModeration records why Meta did not do what was asked, if it is
-- still what is asked.
-- name: FailModeration :exec
UPDATE social_comments SET moderation = NULL, moderation_failure = sqlc.arg(failure)
WHERE id = sqlc.arg(id) AND moderation = sqlc.arg(moderation)::text;
