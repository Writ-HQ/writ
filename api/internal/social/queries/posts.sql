-- ListPosts returns one page of the tenant's posts, newest first, with
-- each one's platform. The cursor is the id of the last post on the page
-- before, which never changes.
-- name: ListPosts :many
SELECT p.*, a.platform
FROM social_posts p
JOIN social_accounts a ON a.id = p.account_id
WHERE p.deleted_at IS NULL
	AND (sqlc.narg(status)::text IS NULL OR p.status = sqlc.narg(status)::text)
	AND (sqlc.narg(account_id)::uuid IS NULL OR p.account_id = sqlc.narg(account_id)::uuid)
	AND (sqlc.narg(after)::uuid IS NULL OR p.id < sqlc.narg(after)::uuid)
ORDER BY p.id DESC
LIMIT sqlc.arg(page_size);

-- ListPostsBySchedule is ListPosts with the next to go out first: posts
-- with no time (they go as soon as they are approved), then by time. The
-- cursor carries the last post's id and time (after_at, NULL for none) as
-- they were when its page was read, so the next page starts there even if
-- that post has been moved or deleted since.
-- name: ListPostsBySchedule :many
SELECT p.*, a.platform
FROM social_posts p
JOIN social_accounts a ON a.id = p.account_id
WHERE p.deleted_at IS NULL
	AND (sqlc.narg(status)::text IS NULL OR p.status = sqlc.narg(status)::text)
	AND (sqlc.narg(account_id)::uuid IS NULL OR p.account_id = sqlc.narg(account_id)::uuid)
	AND (sqlc.narg(after_id)::uuid IS NULL OR (coalesce(p.scheduled_for, '-infinity'::timestamptz), p.id) >
		(coalesce(sqlc.narg(after_at)::timestamptz, '-infinity'::timestamptz), sqlc.narg(after_id)::uuid))
ORDER BY coalesce(p.scheduled_for, '-infinity'::timestamptz), p.id
LIMIT sqlc.arg(page_size);

-- PostEverExisted is whether a cursor names one of the tenant's posts,
-- deleted or not.
-- name: PostEverExisted :one
SELECT EXISTS (SELECT 1 FROM social_posts WHERE id = $1);

-- name: GetPost :one
SELECT p.*, a.platform
FROM social_posts p
JOIN social_accounts a ON a.id = p.account_id
WHERE p.id = $1 AND p.deleted_at IS NULL;

-- name: GetPostForUpdate :one
SELECT * FROM social_posts WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: CreatePost :one
INSERT INTO social_posts (tenant_id, account_id, text, link, scheduled_for, created_by)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.arg(text), sqlc.narg(link), sqlc.narg(scheduled_for),
	sqlc.arg(created_by))
RETURNING id;

-- EditPost changes a post and sends it back to draft, to be approved
-- again.
-- name: EditPost :exec
UPDATE social_posts SET account_id = sqlc.arg(account_id), text = sqlc.arg(text), link = sqlc.narg(link),
	scheduled_for = sqlc.narg(scheduled_for), status = 'draft', failure = NULL,
	approved_by = NULL, approved_at = NULL, container_id = NULL, container_at = NULL
WHERE id = sqlc.arg(id);

-- name: SubmitPost :exec
UPDATE social_posts SET status = 'pending', submitted_by = sqlc.arg(user_id), submitted_at = now(), review_note = NULL,
	sent_back_by = NULL, sent_back_at = NULL, container_id = NULL, container_at = NULL
WHERE id = sqlc.arg(id);

-- ApprovePost returns when, which names the approval to its job.
-- name: ApprovePost :one
UPDATE social_posts SET status = 'scheduled', approved_by = sqlc.arg(user_id), approved_at = now(), review_note = NULL,
	sent_back_by = NULL, sent_back_at = NULL, container_id = NULL, container_at = NULL
WHERE id = sqlc.arg(id)
RETURNING approved_at;

-- name: RejectPost :exec
UPDATE social_posts SET status = 'draft', review_note = sqlc.arg(note), sent_back_by = sqlc.arg(user_id), sent_back_at = now()
WHERE id = sqlc.arg(id);

-- name: DeletePost :exec
UPDATE social_posts SET deleted_at = now() WHERE id = $1;

-- name: MarkPostPublishing :exec
UPDATE social_posts SET status = 'publishing' WHERE id = $1;

-- RequeuePost puts back a post Meta asked Writ to publish later,
-- unpublished.
-- name: RequeuePost :exec
UPDATE social_posts SET status = 'scheduled' WHERE id = $1 AND status = 'publishing';

-- MarkPostPublished records what Meta said, even over a failure recorded
-- in the meantime (by a job rescued while this one was publishing): Meta
-- has the post.
-- name: MarkPostPublished :exec
UPDATE social_posts SET status = 'published', failure = NULL, external_id = sqlc.arg(external_id), published_at = now()
WHERE id = sqlc.arg(id) AND status IN ('publishing', 'failed');

-- name: MarkPostFailed :exec
UPDATE social_posts SET status = 'failed', failure = sqlc.arg(failure)
WHERE id = sqlc.arg(id) AND status IN ('scheduled', 'publishing');

-- Only the purge tool runs this, as writ_owner, while purging.
-- name: PurgeDeletedPosts :execrows
DELETE FROM social_posts WHERE deleted_at < sqlc.arg(before);

-- SetPostContainer records the Instagram container Meta made for a
-- scheduled post, or forgets it (NULL): decision 0034.
-- name: SetPostContainer :exec
UPDATE social_posts SET container_id = sqlc.narg(container_id),
	container_at = CASE WHEN sqlc.narg(container_id)::text IS NULL THEN NULL ELSE now() END
WHERE id = sqlc.arg(id) AND status = 'scheduled';
