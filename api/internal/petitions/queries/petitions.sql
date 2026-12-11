-- Petitions. signatures counts the confirmed ones.

-- name: CreatePetition :one
INSERT INTO petitions (tenant_id, title_en, title_fr, statement_en, statement_fr, addressed_to, goal, show_count, ask_postal_code,
	ask_comment, tag_ids, closes_at, public_key, created_by)
VALUES (current_tenant_id(), sqlc.narg(title_en), sqlc.narg(title_fr), sqlc.arg(statement_en), sqlc.arg(statement_fr),
	sqlc.arg(addressed_to), sqlc.narg(goal), sqlc.arg(show_count), sqlc.arg(ask_postal_code), sqlc.arg(ask_comment),
	sqlc.arg(tag_ids)::uuid[], sqlc.narg(closes_at), sqlc.arg(public_key), sqlc.narg(created_by))
RETURNING id;

-- name: GetPetition :one
SELECT p.*, (
	SELECT count(*) FROM petition_signatures g WHERE g.petition_id = p.id AND g.status = 'confirmed'
)::integer AS signatures
FROM petitions p WHERE p.id = sqlc.arg(id) AND p.deleted_at IS NULL;

-- name: GetPetitionForUpdate :one
SELECT * FROM petitions WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: ListPetitions :many
-- Newest first, after after_id when given. status is as stored, except
-- that an open petition past its closes_at counts as closed.
SELECT p.*, (
	SELECT count(*) FROM petition_signatures g WHERE g.petition_id = p.id AND g.status = 'confirmed'
)::integer AS signatures
FROM petitions p
WHERE p.deleted_at IS NULL
	AND (sqlc.narg(status)::text IS NULL OR (
		CASE WHEN p.status = 'open' AND p.closes_at <= sqlc.arg(now) THEN 'closed' ELSE p.status END) = sqlc.narg(status)::text)
	AND (sqlc.narg(after_id)::uuid IS NULL OR (p.created_at, p.id) < (
		SELECT a.created_at, a.id FROM petitions a WHERE a.id = sqlc.narg(after_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT sqlc.arg(page_size);

-- name: PetitionExists :one
-- Whether a cursor's petition exists, deleted or not.
SELECT EXISTS (SELECT 1 FROM petitions WHERE id = sqlc.arg(id));

-- name: UpdatePetition :exec
UPDATE petitions SET title_en = sqlc.narg(title_en), title_fr = sqlc.narg(title_fr), statement_en = sqlc.arg(statement_en),
	statement_fr = sqlc.arg(statement_fr), addressed_to = sqlc.arg(addressed_to), goal = sqlc.narg(goal),
	show_count = sqlc.arg(show_count), ask_postal_code = sqlc.arg(ask_postal_code), ask_comment = sqlc.arg(ask_comment),
	tag_ids = sqlc.arg(tag_ids)::uuid[], closes_at = sqlc.narg(closes_at)
WHERE id = sqlc.arg(id);

-- name: OpenPetition :exec
UPDATE petitions SET status = 'open', opened_at = now(), closed_at = NULL WHERE id = sqlc.arg(id);

-- name: ClosePetition :exec
UPDATE petitions SET status = 'closed', closed_at = now() WHERE id = sqlc.arg(id);

-- name: DeletePetition :exec
UPDATE petitions SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: HasSignatures :one
-- Whether anyone has signed, confirmed or waiting to: what they signed
-- cannot change.
SELECT EXISTS (
	SELECT 1 FROM petition_signatures WHERE petition_id = sqlc.arg(petition_id) AND status IN ('pending', 'confirmed', 'removed')
);

-- name: FindPublicPetition :one
-- The open petition a page's key names, in any tenant (migration 00076).
-- It runs with no tenant set.
SELECT f.tenant_id::uuid AS tenant_id, f.petition_id::uuid AS petition_id FROM find_petition(sqlc.arg(key)::text) AS f;

-- name: GetAnyPetition :one
SELECT * FROM petitions WHERE id = sqlc.arg(id);
