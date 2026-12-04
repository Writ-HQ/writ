-- Only the purge tool runs these, as writ_owner, while purging.

-- name: PurgeMessagesOfPeople :execrows
DELETE FROM social_messages
WHERE thread_id IN (SELECT id FROM social_threads WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]));

-- PurgeCommentsOfPeople removes the comments in the threads
-- PurgeThreadsOfPeople removes: those linked to the people, and every
-- other comment thread of the same commenter on the same account.
-- name: PurgeCommentsOfPeople :execrows
DELETE FROM social_comments
WHERE thread_id IN (
	SELECT t.id FROM social_threads t WHERE t.person_id = ANY(sqlc.arg(person_ids)::uuid[])
	UNION
	SELECT o.id FROM social_threads o
	JOIN social_threads l ON l.account_id = o.account_id AND l.participant_id = o.participant_id
	WHERE l.person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND l.kind = 'comments' AND o.kind = 'comments');

-- name: PurgeThreadsOfPeople :execrows
DELETE FROM social_threads
WHERE id IN (
	SELECT t.id FROM social_threads t WHERE t.person_id = ANY(sqlc.arg(person_ids)::uuid[])
	UNION
	SELECT o.id FROM social_threads o
	JOIN social_threads l ON l.account_id = o.account_id AND l.participant_id = o.participant_id
	WHERE l.person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND l.kind = 'comments' AND o.kind = 'comments');

-- name: PurgeCommentsOfDeletedThreads :execrows
DELETE FROM social_comments
WHERE thread_id IN (SELECT id FROM social_threads WHERE deleted_at < sqlc.arg(before));

-- name: PurgeMessagesOfDeletedThreads :execrows
DELETE FROM social_messages
WHERE thread_id IN (SELECT id FROM social_threads WHERE deleted_at < sqlc.arg(before));

-- name: PurgeDeletedThreads :execrows
DELETE FROM social_threads WHERE deleted_at < sqlc.arg(before);

-- PurgeMediaOfDeletedPosts runs before PurgeDeletedPosts, with the same
-- time: the pictures of the posts it will remove.
-- name: PurgeMediaOfDeletedPosts :many
DELETE FROM social_media
WHERE post_id IN (SELECT id FROM social_posts WHERE deleted_at < sqlc.arg(before))
RETURNING file_key;

-- PurgeLooseMedia removes pictures on no post since before.
-- name: PurgeLooseMedia :many
DELETE FROM social_media WHERE post_id IS NULL AND updated_at < sqlc.arg(before)
RETURNING file_key;
