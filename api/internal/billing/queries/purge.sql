-- The purge's queries (decision 0021), run as writ_owner inside
-- database.WithPurge.

-- name: PurgeWorkedEvents :execrows
DELETE FROM billing_events WHERE processed_at < sqlc.arg(before);
