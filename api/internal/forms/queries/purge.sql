-- PurgeSubmissionsOfPeople removes the requests that added or found these
-- people. Only the purge tool runs it, as writ_owner, while purging.
-- name: PurgeSubmissionsOfPeople :execrows
DELETE FROM signup_submissions WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- PurgeUnconfirmed removes requests never confirmed that expired before
-- the time given.
-- name: PurgeUnconfirmed :execrows
DELETE FROM signup_submissions WHERE status = 'pending' AND expires_at < sqlc.arg(before);

-- ClearDeletedPictures takes the picture off forms deleted before the time
-- given and returns their file keys, for the purge to delete from storage
-- (decision 0045). The form itself stays, marked deleted.
-- name: ClearDeletedPictures :many
UPDATE signup_forms f SET picture_id = NULL, picture_key = NULL, picture_width = NULL, picture_height = NULL
FROM (
	SELECT d.id, d.picture_key FROM signup_forms d
	WHERE d.deleted_at < sqlc.arg(before) AND d.picture_key IS NOT NULL
	FOR UPDATE
) old
WHERE f.id = old.id
RETURNING old.picture_key::text;
