-- The purge tool's queries (decision 0021), run as writ_owner inside
-- database.WithPurge.

-- name: PurgeRsvpsOfPeople :execrows
DELETE FROM event_rsvps WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeExpiredPending :execrows
-- Answers never confirmed: what a stranger typed and nothing else.
DELETE FROM event_rsvps WHERE status = 'pending' AND pending_until < sqlc.arg(before);

-- name: PurgeRsvpsOfDeletedEvents :execrows
DELETE FROM event_rsvps WHERE event_id IN (SELECT e.id FROM events e WHERE e.deleted_at < sqlc.arg(before));

-- name: PurgeDeletedEvents :execrows
DELETE FROM events WHERE deleted_at < sqlc.arg(before);
