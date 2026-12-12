-- Who answered an event.

-- name: ListRsvps :many
-- Everyone but the answers waiting for their link: going, attended,
-- no-show and cancelled in the order they answered, then the waitlist in
-- its order.
SELECT * FROM event_rsvps
WHERE event_id = sqlc.arg(event_id) AND status <> 'pending'
ORDER BY (status = 'waitlisted'), CASE WHEN status = 'waitlisted' THEN queued_at ELSE created_at END, id;

-- name: CreateTeamRsvp :one
-- A second live answer from the same person finds none.
INSERT INTO event_rsvps (tenant_id, event_id, person_id, status, source, added_by, confirmed_at, queued_at)
VALUES (current_tenant_id(), sqlc.arg(event_id), sqlc.arg(person_id), sqlc.arg(status), 'team', sqlc.narg(added_by), now(),
	CASE WHEN sqlc.arg(status)::text = 'waitlisted' THEN now() END)
ON CONFLICT (tenant_id, event_id, person_id) WHERE person_id IS NOT NULL AND status NOT IN ('pending', 'cancelled') DO NOTHING
RETURNING *;

-- name: GetRsvpForUpdate :one
SELECT * FROM event_rsvps WHERE id = sqlc.arg(id) AND event_id = sqlc.arg(event_id) AND status <> 'pending' FOR UPDATE;

-- name: SetRsvpStatus :one
-- Becoming waitlisted puts them at the end of the waitlist.
UPDATE event_rsvps SET status = sqlc.arg(status), status_changed_by = sqlc.narg(changed_by), status_changed_at = now(),
	queued_at = CASE WHEN sqlc.arg(status)::text = 'waitlisted' AND status <> 'waitlisted' THEN now() ELSE queued_at END
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: PersonAnswer :one
-- The person's live answer to the event, if any.
SELECT * FROM event_rsvps
WHERE event_id = sqlc.arg(event_id) AND person_id = sqlc.arg(person_id) AND status NOT IN ('pending', 'cancelled')
LIMIT 1;

-- name: FirstWaitlisted :one
-- The next on the waitlist, locked.
SELECT * FROM event_rsvps WHERE event_id = sqlc.arg(event_id) AND status = 'waitlisted'
ORDER BY queued_at, id
LIMIT 1
FOR UPDATE;

-- name: Promote :exec
-- A place opened up: the first on the waitlist is going.
UPDATE event_rsvps SET status = 'going', promoted_at = now() WHERE id = sqlc.arg(id) AND status = 'waitlisted';

-- name: RecentlyPending :one
-- Whether this address asked for this event in the last day and has not
-- confirmed.
SELECT EXISTS (
	SELECT 1 FROM event_rsvps
	WHERE event_id = sqlc.arg(event_id) AND status = 'pending' AND lower(email) = lower(sqlc.arg(email)::text)
		AND created_at > now() - interval '1 day'
);

-- name: CreatePending :one
INSERT INTO event_rsvps (tenant_id, event_id, status, source, language, first_name, last_name, email, keep_informed, pending_until)
VALUES (current_tenant_id(), sqlc.arg(event_id), 'pending', 'public', sqlc.arg(language), sqlc.arg(first_name), sqlc.arg(last_name),
	sqlc.arg(email), sqlc.arg(keep_informed), now() + interval '7 days')
RETURNING *;

-- name: GetAnyRsvpForUpdate :one
SELECT * FROM event_rsvps WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: GetAnyRsvp :one
SELECT * FROM event_rsvps WHERE id = sqlc.arg(id);

-- name: SetPendingToken :execrows
-- A pending answer's link's token, made when the link is sent.
UPDATE event_rsvps SET token_hash = sqlc.arg(token_hash)
WHERE id = sqlc.arg(id) AND status = 'pending' AND link_sent_at IS NULL AND pending_until > now();

-- name: MarkLinkSent :exec
UPDATE event_rsvps SET link_sent_at = now() WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: ConfirmPending :exec
-- The pending answer becomes going or waitlisted, or, for someone who
-- already answered, a cancelled request. Either way, what was typed is
-- cleared.
UPDATE event_rsvps SET status = sqlc.arg(status), person_id = sqlc.arg(person_id), confirmed_at = now(),
	queued_at = CASE WHEN sqlc.arg(status)::text = 'waitlisted' THEN now() END,
	first_name = NULL, last_name = NULL, email = NULL
WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: FindRsvpByToken :one
-- The answer a confirmation token was made for, in any tenant (migration
-- 00083). It runs with no tenant set.
SELECT f.tenant_id::uuid AS tenant_id, f.rsvp_id::uuid AS rsvp_id FROM find_event_rsvp(sqlc.arg(token_hash)::bytea) AS f;

-- name: ToRemind :many
-- Those going to an event not yet reminded.
SELECT * FROM event_rsvps
WHERE event_id = sqlc.arg(event_id) AND status = 'going' AND reminded_at IS NULL AND person_id IS NOT NULL
ORDER BY id;

-- name: MarkReminded :execrows
UPDATE event_rsvps SET reminded_at = now() WHERE id = sqlc.arg(id) AND reminded_at IS NULL;

-- name: ToTellOfCancelling :many
-- Those going or waitlisted when the event was cancelled.
SELECT * FROM event_rsvps
WHERE event_id = sqlc.arg(event_id) AND status IN ('going', 'waitlisted') AND person_id IS NOT NULL
ORDER BY id;

-- name: RsvpsOfPersonForUpdate :many
SELECT * FROM event_rsvps WHERE person_id = sqlc.arg(person_id) ORDER BY id FOR UPDATE;

-- name: MoveRsvp :exec
-- Merging: the answer goes to the person kept, or is cancelled if they
-- already have one for the event.
UPDATE event_rsvps SET person_id = sqlc.arg(person_id),
	status = CASE WHEN sqlc.arg(cancel)::boolean THEN 'cancelled' ELSE status END
WHERE id = sqlc.arg(id);

-- name: PersonEvents :many
-- A person's answers with their events, latest event first, before
-- (before_at, before_id) when before_at is given.
SELECT r.id, r.event_id, r.status, r.source, r.created_at, e.title_en, e.title_fr, e.starts_at, e.ends_at,
	(e.cancelled_at IS NOT NULL)::boolean AS event_cancelled, (e.deleted_at IS NOT NULL)::boolean AS event_deleted
FROM event_rsvps r
JOIN events e ON e.tenant_id = r.tenant_id AND e.id = r.event_id
WHERE r.person_id = sqlc.arg(person_id)
	AND (sqlc.narg(before_at)::timestamptz IS NULL OR (e.starts_at, r.id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY e.starts_at DESC, r.id DESC
LIMIT sqlc.arg(page_size);

-- name: PersonEventAt :one
-- Where a page of a person's answers starts again: cursors carry ids only.
SELECT e.starts_at FROM event_rsvps r JOIN events e ON e.tenant_id = r.tenant_id AND e.id = r.event_id
WHERE r.id = sqlc.arg(id) AND r.person_id = sqlc.arg(person_id);
