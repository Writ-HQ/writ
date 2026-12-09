-- Mail templates (decision 0050). Every query runs inside
-- database.WithTenant; row-level security keeps them to the tenant.

-- name: CreateTemplate :one
INSERT INTO mail_templates (tenant_id, name, subject_en, body_en, subject_fr, body_fr, created_by, updated_by)
VALUES (current_tenant_id(), sqlc.arg(name), sqlc.narg(subject_en), sqlc.narg(body_en), sqlc.narg(subject_fr),
	sqlc.narg(body_fr), sqlc.arg(created_by), sqlc.arg(created_by))
RETURNING *;

-- name: CountLiveTemplates :one
SELECT count(*) FROM mail_templates WHERE deleted_at IS NULL;

-- name: GetTemplate :one
SELECT * FROM mail_templates WHERE id = $1 AND deleted_at IS NULL;

-- name: GetTemplateForUpdate :one
SELECT * FROM mail_templates WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: ListTemplates :many
SELECT * FROM mail_templates
WHERE deleted_at IS NULL
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id < sqlc.arg(after)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: UpdateTemplate :one
UPDATE mail_templates SET name = sqlc.arg(name), subject_en = sqlc.narg(subject_en), body_en = sqlc.narg(body_en),
	subject_fr = sqlc.narg(subject_fr), body_fr = sqlc.narg(body_fr), updated_by = sqlc.arg(updated_by)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteTemplate :execrows
UPDATE mail_templates SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;
