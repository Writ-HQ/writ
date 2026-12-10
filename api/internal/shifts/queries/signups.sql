-- Who is on a shift.

-- name: ListSignups :many
-- Everyone on a shift but the holds, in the order they signed up.
SELECT * FROM shift_signups WHERE shift_id = sqlc.arg(shift_id) AND status <> 'held' ORDER BY created_at, id;

-- name: CreateTeamSignup :one
-- A second sign-up of the same person finds none.
INSERT INTO shift_signups (tenant_id, shift_id, person_id, status, source, signed_up_by, confirmed_at)
VALUES (current_tenant_id(), sqlc.arg(shift_id), sqlc.arg(person_id), 'confirmed', 'team', sqlc.narg(signed_up_by), now())
ON CONFLICT (tenant_id, shift_id, person_id) WHERE person_id IS NOT NULL AND status <> 'cancelled' DO NOTHING
RETURNING *;

-- name: GetSignupForUpdate :one
SELECT * FROM shift_signups WHERE id = sqlc.arg(id) AND shift_id = sqlc.arg(shift_id) AND status <> 'held' FOR UPDATE;

-- name: SetSignupStatus :one
UPDATE shift_signups SET status = sqlc.arg(status), status_changed_by = sqlc.narg(changed_by), status_changed_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: RecentlyHeld :one
-- Whether this address asked for this shift in the last day and has not
-- confirmed.
SELECT EXISTS (
	SELECT 1 FROM shift_signups
	WHERE shift_id = sqlc.arg(shift_id) AND status = 'held' AND lower(email) = lower(sqlc.arg(email)::text)
		AND created_at > now() - interval '1 day'
);

-- name: CreateHold :one
INSERT INTO shift_signups (tenant_id, shift_id, status, source, language, first_name, last_name, email, keep_informed, held_until)
VALUES (current_tenant_id(), sqlc.arg(shift_id), 'held', 'public', sqlc.arg(language), sqlc.arg(first_name), sqlc.arg(last_name),
	sqlc.arg(email), sqlc.arg(keep_informed), now() + interval '24 hours')
RETURNING *;

-- name: GetAnySignupForUpdate :one
SELECT * FROM shift_signups WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: SetHoldToken :execrows
-- A hold's link's token, made when the link is sent.
UPDATE shift_signups SET token_hash = sqlc.arg(token_hash)
WHERE id = sqlc.arg(id) AND status = 'held' AND link_sent_at IS NULL AND held_until > now();

-- name: MarkHoldLinkSent :exec
UPDATE shift_signups SET link_sent_at = now() WHERE id = sqlc.arg(id) AND status = 'held';

-- name: ConfirmHold :exec
-- The hold becomes a place on the shift (status confirmed), or, for
-- someone already on it, a cancelled request (status cancelled). Either
-- way, what was typed is cleared.
UPDATE shift_signups SET status = sqlc.arg(status), person_id = sqlc.arg(person_id), confirmed_at = now(),
	first_name = NULL, last_name = NULL, email = NULL
WHERE id = sqlc.arg(id) AND status = 'held';

-- name: PersonOnShift :one
SELECT EXISTS (
	SELECT 1 FROM shift_signups WHERE shift_id = sqlc.arg(shift_id) AND person_id = sqlc.arg(person_id) AND status <> 'cancelled'
);

-- name: FindSignupByToken :one
-- The hold a confirmation token was made for, in any tenant (migration
-- 00069). It runs with no tenant set.
SELECT f.tenant_id::uuid AS tenant_id, f.signup_id::uuid AS signup_id FROM find_shift_signup(sqlc.arg(token_hash)::bytea) AS f;

-- name: GetAnyShift :one
SELECT * FROM shifts WHERE id = sqlc.arg(id);

-- name: UpcomingSignupsOf :many
-- A person's places on shifts not yet over, soonest first.
SELECT g.id, g.shift_id, g.status, s.title_en, s.title_fr, s.starts_at, s.ends_at
FROM shift_signups g
JOIN shifts s ON s.tenant_id = g.tenant_id AND s.id = g.shift_id
WHERE g.person_id = sqlc.arg(person_id) AND g.status = 'confirmed' AND s.deleted_at IS NULL AND s.ends_at > sqlc.arg(now)
ORDER BY s.starts_at, s.id
LIMIT 50;

-- name: SignupsOfPersonForUpdate :many
SELECT * FROM shift_signups WHERE person_id = sqlc.arg(person_id) ORDER BY id FOR UPDATE;

-- name: MoveSignup :exec
-- Merging: the place goes to the person kept, or is cancelled if they
-- already have one on the shift.
UPDATE shift_signups SET person_id = sqlc.arg(person_id),
	status = CASE WHEN sqlc.arg(cancel)::boolean THEN 'cancelled' ELSE status END
WHERE id = sqlc.arg(id);

-- name: ShiftHasMarkedPlaces :one
-- Whether anyone on the shift has been marked attended or a no-show.
SELECT EXISTS (
	SELECT 1 FROM shift_signups WHERE shift_id = sqlc.arg(shift_id) AND status IN ('attended', 'no_show')
);
