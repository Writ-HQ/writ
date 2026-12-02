-- The contacts module's tables are under row-level security with one
-- policy each, the tenant's own rows (migration 00013). Every query here
-- runs inside database.WithTenant and sees that tenant only, so queries do
-- not filter by tenant_id themselves, and inserts take the tenant from
-- current_tenant_id().
--
-- The list order is by last name, then first name, with people who have
-- no last name at the end. The expressions match the people_list_order
-- index. A page starts after the person whose id is the cursor, compared
-- by that person's sort values, read again here: a cursor carries only an
-- id, never a name.

-- name: ListPeople :many
SELECT p.*
FROM people p
WHERE p.deleted_at IS NULL
  AND (sqlc.narg(tag_id)::uuid IS NULL OR EXISTS (
	SELECT 1 FROM person_tags pt
	JOIN tags t ON t.id = pt.tag_id AND t.deleted_at IS NULL
	WHERE pt.person_id = p.id AND pt.tag_id = sqlc.narg(tag_id)::uuid AND pt.deleted_at IS NULL
  ))
  AND (NOT sqlc.arg(filter_language)::boolean OR p.language IS NOT DISTINCT FROM sqlc.narg(language)::text)
  -- pattern is a LIKE pattern for names and email addresses, lowercase,
  -- with the wildcards in the search text escaped. phone_pattern is a
  -- LIKE pattern of digits, set when the search text looks like part of
  -- a phone number.
  AND (sqlc.narg(pattern)::text IS NULL
	OR lower(p.first_name || ' ' || p.last_name) LIKE sqlc.narg(pattern)::text
	OR lower(p.last_name || ' ' || p.first_name) LIKE sqlc.narg(pattern)::text
	OR EXISTS (
		SELECT 1 FROM person_emails e
		WHERE e.person_id = p.id AND e.deleted_at IS NULL
		  AND lower(e.email) LIKE sqlc.narg(pattern)::text
	)
	OR (sqlc.narg(phone_pattern)::text IS NOT NULL AND EXISTS (
		SELECT 1 FROM person_phones ph
		WHERE ph.person_id = p.id AND ph.deleted_at IS NULL
		  AND ph.number LIKE sqlc.narg(phone_pattern)::text
	))
  )
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
	OR ((p.last_name = ''), lower(p.last_name), lower(p.first_name), p.id) > (
		SELECT (a.last_name = ''), lower(a.last_name), lower(a.first_name), a.id
		FROM people a WHERE a.id = sqlc.arg(after)::uuid
	))
ORDER BY (p.last_name = ''), lower(p.last_name), lower(p.first_name), p.id
LIMIT sqlc.arg(page_size);

-- name: GetPerson :one
SELECT * FROM people WHERE id = $1 AND deleted_at IS NULL;

-- GetPersonForUpdate locks a person for a change. Every change to a
-- person, their contact details or their tags starts here, so changes to
-- one person happen one at a time.
-- name: GetPersonForUpdate :one
SELECT * FROM people WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- GetDeletedPersonForUpdate finds a deleted person, to restore them.
-- name: GetDeletedPersonForUpdate :one
SELECT * FROM people WHERE id = $1 AND deleted_at IS NOT NULL FOR UPDATE;

-- name: CreatePerson :one
INSERT INTO people (tenant_id, household_id, first_name, last_name, language)
VALUES (current_tenant_id(), sqlc.narg(household_id), sqlc.arg(first_name), sqlc.arg(last_name), sqlc.narg(language))
RETURNING *;

-- name: UpdatePerson :one
UPDATE people
SET first_name = sqlc.arg(first_name), last_name = sqlc.arg(last_name), language = sqlc.narg(language)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: SetPersonHousehold :one
UPDATE people SET household_id = sqlc.narg(household_id)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeletePerson :execrows
UPDATE people SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: RestorePerson :one
UPDATE people SET deleted_at = NULL WHERE id = $1 AND deleted_at IS NOT NULL
RETURNING *;

-- Contact details. A person's list is replaced as a whole: the old rows
-- are marked deleted and the new ones inserted, numbered from 0.

-- name: ListEmailsOf :many
SELECT person_id, email FROM person_emails
WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND deleted_at IS NULL
ORDER BY person_id, ordinal;

-- name: RemoveEmailsOf :exec
UPDATE person_emails SET deleted_at = now() WHERE person_id = $1 AND deleted_at IS NULL;

-- name: AddEmail :exec
INSERT INTO person_emails (tenant_id, person_id, email, ordinal)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(email), sqlc.arg(ordinal));

-- name: ListPhonesOf :many
SELECT person_id, number, kind FROM person_phones
WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND deleted_at IS NULL
ORDER BY person_id, ordinal;

-- name: RemovePhonesOf :exec
UPDATE person_phones SET deleted_at = now() WHERE person_id = $1 AND deleted_at IS NULL;

-- name: AddPhone :exec
INSERT INTO person_phones (tenant_id, person_id, number, kind, ordinal)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(number), sqlc.arg(kind), sqlc.arg(ordinal));

-- ListNamesOf returns the names of the people among the ids who have not
-- been deleted. Other modules show people through it.
-- name: ListNamesOf :many
SELECT id, first_name, last_name FROM people
WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND deleted_at IS NULL;
