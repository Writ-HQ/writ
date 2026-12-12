-- Events. going counts the places taken (going, attended and no-show);
-- waitlisted counts the waitlist.

-- name: CreateEvent :one
INSERT INTO events (tenant_id, title_en, title_fr, description_en, description_fr, place, online_url, starts_at, ends_at, capacity,
	public, public_key, created_by)
VALUES (current_tenant_id(), sqlc.narg(title_en), sqlc.narg(title_fr), sqlc.arg(description_en), sqlc.arg(description_fr),
	sqlc.arg(place), sqlc.arg(online_url), sqlc.arg(starts_at), sqlc.arg(ends_at), sqlc.narg(capacity), sqlc.arg(public),
	sqlc.arg(public_key), sqlc.narg(created_by))
RETURNING id;

-- name: GetEvent :one
SELECT e.*,
	(SELECT count(*) FROM event_rsvps r WHERE r.event_id = e.id AND r.status IN ('going', 'attended', 'no_show'))::integer AS going,
	(SELECT count(*) FROM event_rsvps r WHERE r.event_id = e.id AND r.status = 'waitlisted')::integer AS waitlisted
FROM events e WHERE e.id = sqlc.arg(id) AND e.deleted_at IS NULL;

-- name: GetEventForUpdate :one
SELECT * FROM events WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: GetAnyEvent :one
-- An event, deleted or not: for links and emails.
SELECT * FROM events WHERE id = sqlc.arg(id);

-- name: ListUpcomingEvents :many
-- Events not yet over, soonest first, after (after_at, after_id) when
-- after_at is given.
SELECT e.*,
	(SELECT count(*) FROM event_rsvps r WHERE r.event_id = e.id AND r.status IN ('going', 'attended', 'no_show'))::integer AS going,
	(SELECT count(*) FROM event_rsvps r WHERE r.event_id = e.id AND r.status = 'waitlisted')::integer AS waitlisted
FROM events e
WHERE e.deleted_at IS NULL AND e.ends_at > sqlc.arg(now)
	AND (sqlc.narg(after_at)::timestamptz IS NULL OR (e.starts_at, e.id) > (sqlc.narg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY e.starts_at, e.id
LIMIT sqlc.arg(page_size);

-- name: ListPastEvents :many
-- Events over, latest first, before (after_at, after_id) when after_at is
-- given.
SELECT e.*,
	(SELECT count(*) FROM event_rsvps r WHERE r.event_id = e.id AND r.status IN ('going', 'attended', 'no_show'))::integer AS going,
	(SELECT count(*) FROM event_rsvps r WHERE r.event_id = e.id AND r.status = 'waitlisted')::integer AS waitlisted
FROM events e
WHERE e.deleted_at IS NULL AND e.ends_at <= sqlc.arg(now)
	AND (sqlc.narg(after_at)::timestamptz IS NULL OR (e.starts_at, e.id) < (sqlc.narg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY e.starts_at DESC, e.id DESC
LIMIT sqlc.arg(page_size);

-- name: EventStartsAt :one
-- Where a page of events starts again: cursors carry ids only.
SELECT starts_at FROM events WHERE id = sqlc.arg(id);

-- name: UpdateEvent :exec
UPDATE events SET title_en = sqlc.narg(title_en), title_fr = sqlc.narg(title_fr), description_en = sqlc.arg(description_en),
	description_fr = sqlc.arg(description_fr), place = sqlc.arg(place), online_url = sqlc.arg(online_url),
	starts_at = sqlc.arg(starts_at), ends_at = sqlc.arg(ends_at), capacity = sqlc.narg(capacity), public = sqlc.arg(public)
WHERE id = sqlc.arg(id);

-- name: CancelEvent :exec
UPDATE events SET cancelled_at = now(), cancelled_by = sqlc.narg(cancelled_by) WHERE id = sqlc.arg(id) AND cancelled_at IS NULL;

-- name: DeleteEvent :exec
UPDATE events SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: FindPublicEvent :one
-- The public event a page's key names, in any tenant (migration 00083).
-- It runs with no tenant set.
SELECT f.tenant_id::uuid AS tenant_id, f.event_id::uuid AS event_id FROM find_event(sqlc.arg(key)::text) AS f;

-- name: EventsStartingBetween :many
-- The live, not cancelled events of every tenant that start after from
-- and by until (migration 00083). It runs with no tenant set.
SELECT f.tenant_id::uuid AS tenant_id, f.event_id::uuid AS event_id
FROM events_starting_between(sqlc.arg(from_at)::timestamptz, sqlc.arg(until_at)::timestamptz) AS f;
