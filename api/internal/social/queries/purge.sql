-- Only the purge tool runs these, as writ_owner, while purging.

-- name: PurgeMessagesOfPeople :execrows
DELETE FROM social_messages
WHERE thread_id IN (SELECT id FROM social_threads WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]));

-- name: PurgeThreadsOfPeople :execrows
DELETE FROM social_threads WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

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
