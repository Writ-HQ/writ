-- Pictures for posts (decision 0034).

-- name: CreateMedia :one
INSERT INTO social_media (id, tenant_id, file_key, content_type, byte_size, width, height, uploaded_by)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.arg(file_key), 'image/jpeg', sqlc.arg(byte_size), sqlc.arg(width),
	sqlc.arg(height), sqlc.arg(uploaded_by))
RETURNING *;

-- name: GetMedia :one
SELECT * FROM social_media WHERE id = $1;

-- DetachPostMedia takes every picture off a post, before its new ones
-- are attached. A picture left off is loose from now.
-- name: DetachPostMedia :exec
UPDATE social_media SET post_id = NULL, position = NULL, alt_text = NULL WHERE post_id = $1;

-- AttachMedia puts one of the tenant's pictures on a post, unless it is on
-- another post.
-- name: AttachMedia :execrows
UPDATE social_media SET post_id = sqlc.arg(post_id), position = sqlc.arg(position), alt_text = sqlc.narg(alt_text)
WHERE id = sqlc.arg(id) AND post_id IS NULL;

-- ListPostMedia returns the pictures of these posts, each post's in order.
-- name: ListPostMedia :many
SELECT * FROM social_media WHERE post_id = ANY(sqlc.arg(post_ids)::uuid[]) ORDER BY post_id, position;
