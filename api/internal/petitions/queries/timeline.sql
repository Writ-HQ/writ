-- A person's signatures, for their timeline (decision 0054).

-- name: Timeline :many
-- Confirmed signatures, newest first, before (before_at,
-- before_id) when before_at is given.
SELECT g.id, g.confirmed_at::timestamptz AS at, p.id AS petition_id, p.title_en, p.title_fr
FROM petition_signatures g
JOIN petitions p ON p.tenant_id = g.tenant_id AND p.id = g.petition_id
WHERE g.person_id = sqlc.arg(person_id) AND g.status = 'confirmed'
	AND (sqlc.narg(before_at)::timestamptz IS NULL
		OR (g.confirmed_at, g.id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY g.confirmed_at DESC, g.id DESC
LIMIT sqlc.arg(page_size);

-- name: TimelineAt :one
-- When a signature on a person's timeline was confirmed: cursors carry
-- ids only.
SELECT confirmed_at::timestamptz FROM petition_signatures
WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id) AND status = 'confirmed';
