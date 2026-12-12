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
  -- list filter: begin (map.sql repeats this block; a test keeps them equal)
  AND (NOT sqlc.arg(filter_language)::boolean OR p.language IS NOT DISTINCT FROM sqlc.narg(language)::text)
  -- The filters lists add. Each is ignored when NULL.
  -- tag_ids: people with at least one of these tags.
  AND (sqlc.narg(tag_ids)::uuid[] IS NULL OR EXISTS (
	SELECT 1 FROM person_tags pt
	JOIN tags t ON t.id = pt.tag_id AND t.deleted_at IS NULL
	WHERE pt.person_id = p.id AND pt.deleted_at IS NULL AND pt.tag_id = ANY(sqlc.narg(tag_ids)::uuid[])
  ))
  -- consent_channel and consent_status: people whose consent now on the
  -- channel is the status (consent.sql).
  AND (sqlc.narg(consent_channel)::text IS NULL OR coalesce((
	SELECT ce.status FROM consent_events ce
	WHERE ce.person_id = p.id AND ce.channel = sqlc.narg(consent_channel)::text
	ORDER BY ce.occurred_at DESC, ce.id DESC
	LIMIT 1
  ), 'not_asked') = sqlc.narg(consent_status)::text)
  -- city: people whose household is in the city, ignoring case.
  AND (sqlc.narg(city)::text IS NULL OR EXISTS (
	SELECT 1 FROM households h WHERE h.id = p.household_id AND lower(h.city) = lower(sqlc.narg(city)::text)
  ))
  -- postal_prefix: letters and digits only, upper case, so it has no
  -- LIKE wildcards; matched against the postal code without spaces.
  AND (sqlc.narg(postal_prefix)::text IS NULL OR EXISTS (
	SELECT 1 FROM households h
	WHERE h.id = p.household_id
	  AND replace(upper(coalesce(h.postal_code, '')), ' ', '') LIKE sqlc.narg(postal_prefix)::text || '%'
  ))
  -- district_id: people whose household is in the riding, as the geo
  -- module placed it (households_in_district, migration 00086).
  AND (sqlc.narg(district_id)::uuid IS NULL OR p.household_id IN (SELECT households_in_district(sqlc.narg(district_id)::uuid)))
  -- field_conditions: a JSON array of {field_id, value}; people with
  -- every one of those values, in live fields.
  AND (sqlc.narg(field_conditions)::jsonb IS NULL OR NOT EXISTS (
	SELECT 1 FROM jsonb_to_recordset(sqlc.narg(field_conditions)::jsonb) AS c(field_id uuid, value jsonb)
	WHERE NOT EXISTS (
		SELECT 1 FROM person_field_values v
		JOIN custom_fields f ON f.id = v.field_id AND f.deleted_at IS NULL
		WHERE v.person_id = p.id AND v.field_id = c.field_id AND v.value = c.value
	)
  ))
  AND (sqlc.narg(has_email)::boolean IS NULL
	OR EXISTS (SELECT 1 FROM person_emails e WHERE e.person_id = p.id AND e.deleted_at IS NULL) = sqlc.narg(has_email)::boolean)
  AND (sqlc.narg(has_phone)::boolean IS NULL
	OR EXISTS (SELECT 1 FROM person_phones ph WHERE ph.person_id = p.id AND ph.deleted_at IS NULL) = sqlc.narg(has_phone)::boolean)
  -- list filter: end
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
INSERT INTO people (tenant_id, household_id, first_name, last_name, language, import_id)
VALUES (
	current_tenant_id(), sqlc.narg(household_id), sqlc.arg(first_name), sqlc.arg(last_name), sqlc.narg(language),
	sqlc.narg(import_id)
)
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

-- FirstEmailsOf returns each person's first address, for mail: the
-- address ListEmailsOf would list first.
-- name: FirstEmailsOf :many
SELECT DISTINCT ON (person_id) person_id, email FROM person_emails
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

-- MatchEmails returns the live people with any of these addresses,
-- compared in lower case.
-- name: MatchEmails :many
SELECT lower(e.email)::text AS email, e.person_id
FROM person_emails e
JOIN people p ON p.id = e.person_id AND p.deleted_at IS NULL
WHERE e.deleted_at IS NULL AND lower(e.email) = ANY(sqlc.arg(emails)::text[]);

-- MatchPhones returns the live people with any of these numbers.
-- name: MatchPhones :many
SELECT ph.number, ph.person_id
FROM person_phones ph
JOIN people p ON p.id = ph.person_id AND p.deleted_at IS NULL
WHERE ph.deleted_at IS NULL AND ph.number = ANY(sqlc.arg(numbers)::text[]);

-- DeleteImported deletes the live people an import created, except those
-- other records were merged into, who now hold more than the import gave.
-- name: DeleteImported :execrows
UPDATE people p SET deleted_at = now()
WHERE p.import_id = sqlc.arg(import_id)::uuid AND p.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM people m WHERE m.merged_into = p.id);

-- CountKeptFromImport counts the live people an import created that
-- DeleteImported leaves.
-- name: CountKeptFromImport :one
SELECT count(*) FROM people p
WHERE p.import_id = sqlc.arg(import_id)::uuid AND p.deleted_at IS NULL;

-- GetAnyPersonForUpdate finds a person whether deleted or not, for
-- package messaging to follow a merged person to the one kept.
-- name: GetAnyPersonForUpdate :one
SELECT * FROM people WHERE id = $1 FOR UPDATE;

-- FindPersonByEmail returns the earliest added live person with this
-- address, compared in lower case.
-- name: FindPersonByEmail :one
SELECT p.id FROM people p
JOIN person_emails e ON e.person_id = p.id AND e.deleted_at IS NULL
WHERE p.deleted_at IS NULL AND lower(e.email) = lower(sqlc.arg(email)::text)
ORDER BY p.id
LIMIT 1;

-- LivePeopleByID returns those of the people who are live, for messages
-- Writ sends to one person at a time (decision 0051).
-- name: LivePeopleByID :many
SELECT * FROM people WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND deleted_at IS NULL ORDER BY id;

-- PeopleWithDateOn returns the live people whose value in a date field
-- falls on one of the days, written MM-DD, whatever the year.
-- name: PeopleWithDateOn :many
SELECT v.person_id FROM person_field_values v
JOIN people p ON p.id = v.person_id AND p.deleted_at IS NULL
WHERE v.field_id = sqlc.arg(field_id) AND jsonb_typeof(v.value) = 'string'
  AND substring(v.value #>> '{}' FROM 6 FOR 5) = ANY(sqlc.arg(days)::text[])
ORDER BY v.person_id;
