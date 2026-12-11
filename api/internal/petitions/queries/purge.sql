-- The purge tool's queries (decision 0021), run as writ_owner inside
-- database.WithPurge.

-- name: PurgeSignaturesOfPeople :execrows
DELETE FROM petition_signatures WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeExpiredPending :execrows
-- Signatures never confirmed: what a stranger typed and nothing else.
DELETE FROM petition_signatures WHERE status = 'pending' AND expires_at < sqlc.arg(before);

-- name: PurgeSignaturesOfDeletedPetitions :execrows
DELETE FROM petition_signatures WHERE petition_id IN (SELECT p.id FROM petitions p WHERE p.deleted_at < sqlc.arg(before));

-- name: PurgeDeletedPetitions :execrows
DELETE FROM petitions WHERE deleted_at < sqlc.arg(before);
