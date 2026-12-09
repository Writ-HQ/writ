-- name: CreateForm :one
INSERT INTO signup_forms (tenant_id, public_key, name, status, title_en, intro_en, title_fr, intro_fr, ask_phone,
	tag_ids, created_by, thanks_en, thanks_fr, picture_alt_en, picture_alt_fr)
VALUES (current_tenant_id(), sqlc.arg(public_key), sqlc.arg(name), sqlc.arg(status), sqlc.arg(title_en),
	sqlc.arg(intro_en), sqlc.arg(title_fr), sqlc.arg(intro_fr), sqlc.arg(ask_phone), sqlc.arg(tag_ids)::uuid[],
	sqlc.arg(created_by), sqlc.arg(thanks_en), sqlc.arg(thanks_fr), sqlc.arg(picture_alt_en), sqlc.arg(picture_alt_fr))
RETURNING *;

-- name: GetForm :one
SELECT * FROM signup_forms WHERE id = $1 AND deleted_at IS NULL;

-- name: GetFormForUpdate :one
SELECT * FROM signup_forms WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- GetAnyForm returns a form even if it was deleted: a request made
-- before can still be confirmed.
-- name: GetAnyForm :one
SELECT * FROM signup_forms WHERE id = $1;

-- ListForms returns one page of the tenant's forms, newest first.
-- name: ListForms :many
SELECT * FROM signup_forms
WHERE deleted_at IS NULL
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id < sqlc.arg(after)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- HasOpenForm says whether the tenant has a signup form open (Today's
-- checklist, decision 0048).
-- name: HasOpenForm :one
SELECT EXISTS (SELECT 1 FROM signup_forms WHERE deleted_at IS NULL AND status = 'open');

-- name: UpdateForm :one
UPDATE signup_forms SET name = sqlc.arg(name), status = sqlc.arg(status), title_en = sqlc.arg(title_en),
	intro_en = sqlc.arg(intro_en), title_fr = sqlc.arg(title_fr), intro_fr = sqlc.arg(intro_fr),
	ask_phone = sqlc.arg(ask_phone), tag_ids = sqlc.arg(tag_ids)::uuid[],
	thanks_en = sqlc.arg(thanks_en), thanks_fr = sqlc.arg(thanks_fr),
	picture_alt_en = sqlc.arg(picture_alt_en), picture_alt_fr = sqlc.arg(picture_alt_fr)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- SetPicture gives a form its picture, or takes it away (all NULL).
-- name: SetPicture :one
UPDATE signup_forms SET picture_id = sqlc.narg(picture_id), picture_key = sqlc.narg(picture_key),
	picture_width = sqlc.narg(picture_width), picture_height = sqlc.narg(picture_height)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteForm :execrows
UPDATE signup_forms SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- FormStats counts each form's requests: pending ones not yet expired,
-- and confirmed ones.
-- name: FormStats :many
SELECT form_id,
	count(*) FILTER (WHERE status = 'pending' AND expires_at > now())::integer AS pending,
	count(*) FILTER (WHERE status = 'confirmed')::integer AS confirmed
FROM signup_submissions
WHERE form_id = ANY(sqlc.arg(form_ids)::uuid[])
GROUP BY form_id;

-- FindForm finds an open form by its public key, in any tenant
-- (migration 00025). It runs with no tenant set.
-- name: FindForm :one
SELECT f.tenant_id::uuid AS tenant_id, f.form_id::uuid AS form_id
FROM find_signup_form(sqlc.arg(public_key)::text) AS f;
