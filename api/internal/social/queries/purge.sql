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
