-- Tags and which people carry them (migration 00013). See people.sql for
-- how these queries are scoped to the tenant.

-- ListTags returns one page of the tenant's tags in name order, after the
-- tag whose id is the cursor.
-- name: ListTags :many
SELECT * FROM tags t
WHERE t.deleted_at IS NULL
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
	OR (lower(t.name), t.id) > (SELECT lower(a.name), a.id FROM tags a WHERE a.id = sqlc.arg(after)::uuid))
ORDER BY lower(t.name), t.id
LIMIT sqlc.arg(page_size);

-- name: CreateTag :one
INSERT INTO tags (tenant_id, name) VALUES (current_tenant_id(), sqlc.arg(name))
RETURNING *;

-- TagsByName returns the live tags with any of these names, compared in
-- lower case, for an import that names its tags (decision 0092).
-- name: TagsByName :many
SELECT id, lower(name)::text AS name FROM tags
WHERE deleted_at IS NULL AND lower(name) = ANY(sqlc.arg(names)::text[]);

-- name: GetTagForUpdate :one
SELECT * FROM tags WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: RenameTag :one
UPDATE tags SET name = sqlc.arg(name) WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteTag :execrows
UPDATE tags SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- RemoveTagFromEveryone takes a deleted tag off everyone who had it,
-- deleted people included, and returns how many that was.
-- name: RemoveTagFromEveryone :execrows
UPDATE person_tags SET deleted_at = now() WHERE tag_id = $1 AND deleted_at IS NULL;

-- CountLiveTags counts how many of the ids are tags of this tenant that
-- have not been deleted.
-- name: CountLiveTags :one
SELECT count(*) FROM tags WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND deleted_at IS NULL;

-- ListTagsOf returns the live tags of each person, in name order.
-- name: ListTagsOf :many
SELECT pt.person_id, t.id, t.name
FROM person_tags pt
JOIN tags t ON t.id = pt.tag_id AND t.deleted_at IS NULL
WHERE pt.person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND pt.deleted_at IS NULL
ORDER BY pt.person_id, lower(t.name), t.id;

-- name: ListTagIDsOf :many
SELECT tag_id FROM person_tags WHERE person_id = $1 AND deleted_at IS NULL;

-- name: AddPersonTag :exec
INSERT INTO person_tags (tenant_id, person_id, tag_id)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(tag_id));

-- name: RemovePersonTags :exec
UPDATE person_tags SET deleted_at = now()
WHERE person_id = sqlc.arg(person_id) AND tag_id = ANY(sqlc.arg(tag_ids)::uuid[]) AND deleted_at IS NULL;

-- AddPersonTagIfMissing gives a person a tag they may already have.
-- name: AddPersonTagIfMissing :exec
INSERT INTO person_tags (tenant_id, person_id, tag_id)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(tag_id))
ON CONFLICT DO NOTHING;
