-- The purge tool's queries (decision 0021), run as writ_owner inside
-- database.WithPurge.

-- name: PurgeHoursOfPeople :execrows
DELETE FROM volunteer_hours WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeSignupsOfPeople :execrows
DELETE FROM shift_signups WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeProfilesOfPeople :execrows
DELETE FROM volunteer_profiles WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeExpiredHolds :execrows
-- Holds never confirmed: what a stranger typed and nothing else.
DELETE FROM shift_signups WHERE status = 'held' AND held_until < sqlc.arg(before);

-- name: DetachHoursOfDeletedShifts :exec
-- Hours given on a shift about to go stay the person's.
UPDATE volunteer_hours SET shift_id = NULL, signup_id = NULL
WHERE shift_id IN (SELECT s.id FROM shifts s WHERE s.deleted_at < sqlc.arg(before));

-- name: PurgeSignupsOfDeletedShifts :execrows
DELETE FROM shift_signups WHERE shift_id IN (SELECT s.id FROM shifts s WHERE s.deleted_at < sqlc.arg(before));

-- name: PurgeDeletedShifts :execrows
DELETE FROM shifts WHERE deleted_at < sqlc.arg(before);

-- name: PurgeDeletedHours :execrows
DELETE FROM volunteer_hours WHERE deleted_at < sqlc.arg(before);
