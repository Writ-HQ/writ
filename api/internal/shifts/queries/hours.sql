-- Hours volunteers gave.

-- name: CreateHours :one
-- A sign-up's hours are recorded at most once: a second try finds none.
INSERT INTO volunteer_hours (tenant_id, person_id, shift_id, signup_id, worked_on, minutes, note, recorded_by)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.narg(shift_id), sqlc.narg(signup_id), sqlc.arg(worked_on), sqlc.arg(minutes),
	sqlc.arg(note), sqlc.narg(recorded_by))
ON CONFLICT (tenant_id, signup_id) WHERE signup_id IS NOT NULL AND deleted_at IS NULL DO NOTHING
RETURNING *;

-- name: GetHoursForUpdate :one
SELECT * FROM volunteer_hours WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: UpdateHours :one
UPDATE volunteer_hours SET worked_on = sqlc.arg(worked_on), minutes = sqlc.arg(minutes), note = sqlc.arg(note)
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteHours :exec
UPDATE volunteer_hours SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: DeleteHoursOfSignup :exec
UPDATE volunteer_hours SET deleted_at = now() WHERE signup_id = sqlc.arg(signup_id) AND deleted_at IS NULL;

-- name: HoursOfSignups :many
SELECT * FROM volunteer_hours WHERE signup_id = ANY(sqlc.arg(signup_ids)::uuid[]) AND deleted_at IS NULL;

-- name: ListPersonHours :many
-- A person's hours, latest day first, before (before_on, before_id) when
-- before_on is given, with the shift's titles.
SELECT h.*, s.title_en AS shift_title_en, s.title_fr AS shift_title_fr
FROM volunteer_hours h
LEFT JOIN shifts s ON s.tenant_id = h.tenant_id AND s.id = h.shift_id
WHERE h.person_id = sqlc.arg(person_id) AND h.deleted_at IS NULL
	AND (sqlc.narg(before_on)::date IS NULL OR (h.worked_on, h.id) < (sqlc.narg(before_on)::date, sqlc.arg(before_id)::uuid))
ORDER BY h.worked_on DESC, h.id DESC
LIMIT sqlc.arg(page_size);

-- name: GetHoursWithShift :one
SELECT h.*, s.title_en AS shift_title_en, s.title_fr AS shift_title_fr
FROM volunteer_hours h
LEFT JOIN shifts s ON s.tenant_id = h.tenant_id AND s.id = h.shift_id
WHERE h.id = sqlc.arg(id);

-- name: PersonMinutes :one
SELECT coalesce(sum(minutes), 0)::bigint FROM volunteer_hours WHERE person_id = sqlc.arg(person_id) AND deleted_at IS NULL;

-- name: MoveHours :exec
UPDATE volunteer_hours SET person_id = sqlc.arg(to_person) WHERE person_id = sqlc.arg(from_person);

-- name: HoursWorkedOn :one
-- Where a page of a person's hours starts again: cursors carry ids only.
SELECT worked_on FROM volunteer_hours WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id);

-- name: MoveShiftHours :execrows
-- When a shift's times change, hours from its attended places that are
-- still as they were logged follow them. Hours the team changed stay.
UPDATE volunteer_hours SET worked_on = sqlc.arg(new_day), minutes = sqlc.arg(new_minutes)
WHERE shift_id = sqlc.arg(shift_id) AND signup_id IS NOT NULL AND deleted_at IS NULL
	AND worked_on = sqlc.arg(old_day) AND minutes = sqlc.arg(old_minutes);
