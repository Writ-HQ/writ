-- PurgeSubmissionsOfPeople removes the requests that added or found these
-- people. Only the purge tool runs it, as writ_owner, while purging.
-- name: PurgeSubmissionsOfPeople :execrows
DELETE FROM signup_submissions WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- PurgeUnconfirmed removes requests never confirmed that expired before
-- the time given.
-- name: PurgeUnconfirmed :execrows
DELETE FROM signup_submissions WHERE status = 'pending' AND expires_at < sqlc.arg(before);
