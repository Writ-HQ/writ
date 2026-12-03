-- Consent per person and channel (migration 00014), append-only. See
-- people.sql for how these queries are scoped to the tenant.

-- name: RecordConsent :one
INSERT INTO consent_events (tenant_id, person_id, channel, status, source, note, occurred_at, recorded_by)
VALUES (
	current_tenant_id(), sqlc.arg(person_id), sqlc.arg(channel), sqlc.arg(status), sqlc.arg(source),
	sqlc.narg(note), sqlc.arg(occurred_at), sqlc.narg(recorded_by)
)
RETURNING *;

-- CurrentConsentOf returns each person's latest change on each channel:
-- their consent there now. Channels with no row are not_asked.
-- name: CurrentConsentOf :many
SELECT DISTINCT ON (person_id, channel) person_id, channel, status
FROM consent_events
WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[])
ORDER BY person_id, channel, occurred_at DESC, id DESC;

-- CurrentConsentOn is CurrentConsentOf for one channel: each person's
-- latest change there. People with no row are not_asked.
-- name: CurrentConsentOn :many
SELECT DISTINCT ON (person_id) person_id, status
FROM consent_events
WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND channel = sqlc.arg(channel)::text
ORDER BY person_id, occurred_at DESC, id DESC;

-- ListConsentHistory returns one page of a person's changes, newest
-- first, after the change whose id is the cursor.
-- name: ListConsentHistory :many
SELECT * FROM consent_events c
WHERE c.person_id = sqlc.arg(person_id)
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
	OR (c.occurred_at, c.id) < (SELECT a.occurred_at, a.id FROM consent_events a WHERE a.id = sqlc.arg(after)::uuid))
ORDER BY c.occurred_at DESC, c.id DESC
LIMIT sqlc.arg(page_size);
