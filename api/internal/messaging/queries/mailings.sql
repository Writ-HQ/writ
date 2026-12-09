-- name: CreateMailing :one
INSERT INTO mailings (tenant_id, name, subject_en, body_en, subject_fr, body_fr, list_id, require_opt_in, created_by)
VALUES (current_tenant_id(), sqlc.arg(name), sqlc.narg(subject_en), sqlc.narg(body_en), sqlc.narg(subject_fr),
	sqlc.narg(body_fr), sqlc.narg(list_id), sqlc.arg(require_opt_in), sqlc.arg(created_by))
RETURNING *;

-- name: GetMailing :one
SELECT * FROM mailings WHERE id = $1 AND deleted_at IS NULL;

-- name: GetMailingForUpdate :one
SELECT * FROM mailings WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- ListMailings returns one page of the tenant's mailings, newest first.
-- name: ListMailings :many
SELECT * FROM mailings
WHERE deleted_at IS NULL
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id < sqlc.arg(after)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: UpdateDraft :one
UPDATE mailings SET name = sqlc.arg(name), subject_en = sqlc.narg(subject_en), body_en = sqlc.narg(body_en),
	subject_fr = sqlc.narg(subject_fr), body_fr = sqlc.narg(body_fr), list_id = sqlc.narg(list_id),
	require_opt_in = sqlc.arg(require_opt_in), picture_alt_en = sqlc.arg(picture_alt_en), picture_alt_fr = sqlc.arg(picture_alt_fr)
WHERE id = sqlc.arg(id) AND status = 'draft' AND deleted_at IS NULL
RETURNING *;

-- DeleteDraft deletes a draft, and forgets its picture, whose file the
-- caller then removes.
-- name: DeleteDraft :execrows
UPDATE mailings SET deleted_at = now(), picture_id = NULL, picture_key = NULL, picture_width = NULL, picture_height = NULL
WHERE id = $1 AND status = 'draft' AND deleted_at IS NULL;

-- name: StartSending :one
UPDATE mailings SET status = 'sending', sent_by = sqlc.arg(sent_by), started_at = now(),
	recipient_count = sqlc.arg(recipient_count)
WHERE id = sqlc.arg(id) AND status = 'draft' AND deleted_at IS NULL
RETURNING *;

-- name: FinishSending :execrows
UPDATE mailings SET status = 'sent', finished_at = now() WHERE id = $1 AND status = 'sending';

-- name: CancelSending :one
UPDATE mailings SET status = 'cancelled', finished_at = now() WHERE id = $1 AND status = 'sending'
RETURNING *;

-- MailingStats counts what happened to each mailing's recipients.
-- name: MailingStats :many
SELECT mailing_id,
	count(*) FILTER (WHERE status IN ('queued', 'sending'))::integer AS waiting,
	count(*) FILTER (WHERE status = 'sent')::integer AS sent,
	count(*) FILTER (WHERE status = 'failed')::integer AS failed,
	count(*) FILTER (WHERE status = 'cancelled')::integer AS cancelled,
	count(delivered_at)::integer AS delivered,
	count(bounced_at)::integer AS bounced,
	count(complained_at)::integer AS complained,
	count(opened_at)::integer AS opened,
	count(clicked_at)::integer AS clicked,
	count(unsubscribed_at)::integer AS unsubscribed
FROM mailing_recipients
WHERE mailing_id = ANY(sqlc.arg(mailing_ids)::uuid[])
GROUP BY mailing_id;

-- SetMailingPicture gives a draft its picture, or with NULLs takes it
-- away (decision 0052). The descriptions stay for the next picture.
-- name: SetMailingPicture :one
UPDATE mailings SET picture_id = sqlc.narg(picture_id), picture_key = sqlc.narg(picture_key),
	picture_width = sqlc.narg(picture_width), picture_height = sqlc.narg(picture_height)
WHERE id = sqlc.arg(id) AND status = 'draft' AND deleted_at IS NULL
RETURNING *;
