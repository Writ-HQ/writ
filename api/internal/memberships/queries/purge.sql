-- The purge tool's queries (decision 0021), run as writ_owner inside
-- database.WithPurge.

-- name: PurgeCancellationsOfPeople :execrows
DELETE FROM membership_cancellations WHERE membership_id IN (
	SELECT id FROM person_memberships WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]));

-- name: PurgeTermsOfPeople :execrows
DELETE FROM membership_terms WHERE membership_id IN (
	SELECT id FROM person_memberships WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]));

-- name: PurgeMembershipsOfPeople :execrows
DELETE FROM person_memberships WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeCancellationsDeletedBefore :execrows
DELETE FROM membership_cancellations WHERE membership_id IN (
	SELECT id FROM person_memberships WHERE deleted_at < sqlc.arg(before));

-- name: PurgeTermsDeletedBefore :execrows
DELETE FROM membership_terms WHERE membership_id IN (
	SELECT id FROM person_memberships WHERE deleted_at < sqlc.arg(before));

-- name: PurgeMembershipsDeletedBefore :execrows
DELETE FROM person_memberships WHERE deleted_at < sqlc.arg(before);
