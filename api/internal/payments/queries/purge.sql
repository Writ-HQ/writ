-- The purge's queries (decision 0021), run as writ_owner inside
-- database.WithPurge.

-- name: ForgetPayersOf :execrows
UPDATE payments SET person_id = NULL, payer_name = NULL, payer_email = NULL, updated_at = now()
WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: ForgetSubscribersOf :execrows
UPDATE payment_subscriptions SET person_id = NULL, updated_at = now()
WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeWorkedEvents :execrows
DELETE FROM payment_events WHERE processed_at < sqlc.arg(before);
