-- Custom fields and their values (migration 00015). See people.sql for how
-- these queries are scoped to the tenant.

-- ListFields returns one page of the tenant's live fields in the order
-- they were made, after the field whose id is the cursor.
-- name: ListFields :many
SELECT * FROM custom_fields
WHERE deleted_at IS NULL AND id > sqlc.arg(after)::uuid
ORDER BY id
LIMIT sqlc.arg(page_size);

-- name: ListFieldsByID :many
SELECT * FROM custom_fields WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND deleted_at IS NULL;

-- name: CountLiveFields :one
SELECT count(*) FROM custom_fields WHERE deleted_at IS NULL;

-- name: CreateField :one
INSERT INTO custom_fields (tenant_id, label, kind, options)
VALUES (current_tenant_id(), sqlc.arg(label), sqlc.arg(kind), sqlc.arg(options)::text[])
RETURNING *;

-- name: GetFieldForUpdate :one
SELECT * FROM custom_fields WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: UpdateField :one
UPDATE custom_fields SET label = sqlc.arg(label), options = sqlc.arg(options)::text[]
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteField :execrows
UPDATE custom_fields SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- CountValuesAmong counts the values of a choice field that are one of
-- the given choices, deleted people included, since they can be restored.
-- name: CountValuesAmong :one
SELECT count(*) FROM person_field_values
WHERE field_id = sqlc.arg(field_id) AND value #>> '{}' = ANY(sqlc.arg(choices)::text[]);

-- CountValuesOf counts the people with a value in a field.
-- name: CountValuesOf :one
SELECT count(*) FROM person_field_values WHERE field_id = $1 AND value IS NOT NULL;

-- ListFieldValuesOf returns the values people have in live fields.
-- name: ListFieldValuesOf :many
SELECT v.person_id, v.field_id, v.value
FROM person_field_values v
JOIN custom_fields f ON f.id = v.field_id AND f.deleted_at IS NULL
WHERE v.person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND v.value IS NOT NULL
ORDER BY v.person_id, v.field_id;

-- SetFieldValue sets or, with a NULL value, clears a person's value.
-- name: SetFieldValue :exec
INSERT INTO person_field_values (tenant_id, person_id, field_id, value)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(field_id), sqlc.narg(value))
ON CONFLICT ON CONSTRAINT person_field_values_person_field_key DO UPDATE SET value = EXCLUDED.value;
