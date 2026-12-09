-- The activities module's queries (decision 0054). Each runs inside
-- database.WithTenant, so row-level security keeps it to one tenant.

-- name: CreateActivity :one
INSERT INTO activities (tenant_id, person_id, kind, summary, details, occurred_at, recorded_by)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(kind), sqlc.arg(summary), sqlc.arg(details),
	sqlc.arg(occurred_at), sqlc.arg(recorded_by))
RETURNING *;

-- GetActivityForUpdate reads a live activity and locks it.
-- name: GetActivityForUpdate :one
SELECT * FROM activities WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: UpdateActivity :one
UPDATE activities SET kind = sqlc.arg(kind), summary = sqlc.arg(summary), details = sqlc.arg(details),
	occurred_at = sqlc.arg(occurred_at)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteActivity :execrows
UPDATE activities SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- ListTimeline is one page of a person's live activities, newest first,
-- before (occurred_at, id) when before_at is given.
-- name: ListTimeline :many
SELECT * FROM activities
WHERE person_id = sqlc.arg(person_id) AND deleted_at IS NULL
	AND (sqlc.narg(before_at)::timestamptz IS NULL OR (occurred_at, id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(page_size);

-- TimelineAt is when a live activity of the person happened.
-- name: TimelineAt :one
SELECT occurred_at FROM activities WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id) AND deleted_at IS NULL;

-- MovePersonActivities moves every activity of one person to another, when
-- the two are merged.
-- name: MovePersonActivities :execrows
UPDATE activities SET person_id = sqlc.arg(to_person) WHERE person_id = sqlc.arg(from_person);
