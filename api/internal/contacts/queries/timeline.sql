-- A person's timeline (decision 0054): their consent changes, newest
-- first, before (occurred_at, id) when before_at is given. The note is
-- left out: the timeline shows what changed, and the consent history has
-- the rest.

-- name: ListTimelineConsent :many
SELECT id, channel, status, source, recorded_by, occurred_at
FROM consent_events
WHERE person_id = sqlc.arg(person_id)
	AND (sqlc.narg(before_at)::timestamptz IS NULL OR (occurred_at, id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(page_size);

-- name: TimelineConsentAt :one
SELECT occurred_at FROM consent_events WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id);
