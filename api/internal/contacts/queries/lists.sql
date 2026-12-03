-- Lists and their assignments (migration 00017). See people.sql for how
-- these queries are scoped to the tenant.

-- ListLists returns one page of the tenant's live lists in name order,
-- or, with only_assigned_to, only the lists assigned to that user.
-- name: ListLists :many
SELECT l.* FROM lists l
WHERE l.deleted_at IS NULL
  AND (sqlc.narg(only_assigned_to)::uuid IS NULL OR EXISTS (
	SELECT 1 FROM list_assignments a
	WHERE a.list_id = l.id AND a.user_id = sqlc.narg(only_assigned_to)::uuid AND a.deleted_at IS NULL
  ))
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
	OR (lower(l.name), l.id) > (SELECT lower(x.name), x.id FROM lists x WHERE x.id = sqlc.arg(after)::uuid))
ORDER BY lower(l.name), l.id
LIMIT sqlc.arg(page_size);

-- name: GetList :one
SELECT * FROM lists WHERE id = $1 AND deleted_at IS NULL;

-- name: GetListForUpdate :one
SELECT * FROM lists WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: CreateList :one
INSERT INTO lists (tenant_id, name, filter, created_by)
VALUES (current_tenant_id(), sqlc.arg(name), sqlc.arg(filter), sqlc.narg(created_by))
RETURNING *;

-- name: UpdateList :one
UPDATE lists SET name = sqlc.arg(name), filter = sqlc.arg(filter)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteList :execrows
UPDATE lists SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: IsAssigned :one
SELECT EXISTS (
	SELECT 1 FROM list_assignments WHERE list_id = sqlc.arg(list_id) AND user_id = sqlc.arg(user_id) AND deleted_at IS NULL
);

-- name: ListAssignees :many
SELECT list_id, user_id FROM list_assignments
WHERE list_id = ANY(sqlc.arg(list_ids)::uuid[]) AND deleted_at IS NULL
ORDER BY list_id, created_at, id;

-- name: Unassign :exec
UPDATE list_assignments SET deleted_at = now()
WHERE list_id = sqlc.arg(list_id) AND user_id = ANY(sqlc.arg(user_ids)::uuid[]) AND deleted_at IS NULL;

-- name: Assign :exec
INSERT INTO list_assignments (tenant_id, list_id, user_id)
VALUES (current_tenant_id(), sqlc.arg(list_id), sqlc.arg(user_id));

-- UnassignUser takes a user off every list in the tenant.
-- name: UnassignUser :execrows
UPDATE list_assignments SET deleted_at = now()
WHERE user_id = sqlc.arg(user_id) AND deleted_at IS NULL;

-- name: BumpAssigneesVersion :one
UPDATE lists SET assignees_version = assignees_version + 1
WHERE id = sqlc.arg(id)
RETURNING *;
