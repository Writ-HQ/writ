-- Shifts. taken counts the places filled: everyone signed up but not
-- cancelled, and holds from the public page still within their 24 hours.

-- name: CreateShift :one
INSERT INTO shifts (tenant_id, title_en, title_fr, description_en, description_fr, place, starts_at, ends_at, spots, skill_ids,
	public, public_key, created_by)
VALUES (current_tenant_id(), sqlc.narg(title_en), sqlc.narg(title_fr), sqlc.arg(description_en), sqlc.arg(description_fr),
	sqlc.arg(place), sqlc.arg(starts_at), sqlc.arg(ends_at), sqlc.arg(spots), sqlc.arg(skill_ids)::uuid[], sqlc.arg(public),
	sqlc.arg(public_key), sqlc.narg(created_by))
RETURNING id;

-- name: GetShift :one
SELECT s.*, (
	SELECT count(*) FROM shift_signups g
	WHERE g.shift_id = s.id AND (g.status IN ('confirmed', 'attended', 'no_show') OR (g.status = 'held' AND g.held_until > now()))
)::integer AS taken
FROM shifts s WHERE s.id = sqlc.arg(id) AND s.deleted_at IS NULL;

-- name: GetShiftForUpdate :one
SELECT * FROM shifts WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: ListUpcomingShifts :many
-- Shifts not yet over, soonest first, after (after_at, after_id) when
-- after_at is given.
SELECT s.*, (
	SELECT count(*) FROM shift_signups g
	WHERE g.shift_id = s.id AND (g.status IN ('confirmed', 'attended', 'no_show') OR (g.status = 'held' AND g.held_until > now()))
)::integer AS taken
FROM shifts s
WHERE s.deleted_at IS NULL AND s.ends_at > sqlc.arg(now)
	AND (sqlc.narg(after_at)::timestamptz IS NULL OR (s.starts_at, s.id) > (sqlc.narg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY s.starts_at, s.id
LIMIT sqlc.arg(page_size);

-- name: ListPastShifts :many
-- Shifts over, latest first, before (after_at, after_id) when after_at is
-- given.
SELECT s.*, (
	SELECT count(*) FROM shift_signups g
	WHERE g.shift_id = s.id AND (g.status IN ('confirmed', 'attended', 'no_show') OR (g.status = 'held' AND g.held_until > now()))
)::integer AS taken
FROM shifts s
WHERE s.deleted_at IS NULL AND s.ends_at <= sqlc.arg(now)
	AND (sqlc.narg(after_at)::timestamptz IS NULL OR (s.starts_at, s.id) < (sqlc.narg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY s.starts_at DESC, s.id DESC
LIMIT sqlc.arg(page_size);

-- name: UpdateShift :exec
UPDATE shifts SET title_en = sqlc.narg(title_en), title_fr = sqlc.narg(title_fr), description_en = sqlc.arg(description_en),
	description_fr = sqlc.arg(description_fr), place = sqlc.arg(place), starts_at = sqlc.arg(starts_at), ends_at = sqlc.arg(ends_at),
	spots = sqlc.arg(spots), skill_ids = sqlc.arg(skill_ids)::uuid[], public = sqlc.arg(public)
WHERE id = sqlc.arg(id);

-- name: DeleteShift :exec
UPDATE shifts SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: FindPublicShift :one
-- The public shift a page's key names, in any tenant (migration 00069).
-- It runs with no tenant set.
SELECT f.tenant_id::uuid AS tenant_id, f.shift_id::uuid AS shift_id FROM find_volunteer_shift(sqlc.arg(key)::text) AS f;

-- name: ShiftStartsAt :one
-- Where a page of shifts starts again: cursors carry ids only.
SELECT starts_at FROM shifts WHERE id = sqlc.arg(id);
