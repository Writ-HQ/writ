-- Duplicates and merging (migration 00018). See people.sql for how these
-- queries are scoped to the tenant.

-- FindDuplicatesOf returns the live people who may be the same as this
-- one: sharing an email address (ignoring case) or a phone number, or
-- with the same first and last name (ignoring case, both given). Each
-- row says which of those hold, and whether they share a household.
-- name: FindDuplicatesOf :many
WITH me AS (
	SELECT * FROM people WHERE people.id = sqlc.arg(person_id)::uuid AND people.deleted_at IS NULL
),
candidates AS (
	SELECT b.person_id AS id
	FROM person_emails a
	JOIN person_emails b ON lower(b.email) = lower(a.email) AND b.deleted_at IS NULL
	WHERE a.person_id = sqlc.arg(person_id)::uuid AND a.deleted_at IS NULL
	UNION
	SELECT b.person_id
	FROM person_phones a
	JOIN person_phones b ON b.number = a.number AND b.deleted_at IS NULL
	WHERE a.person_id = sqlc.arg(person_id)::uuid AND a.deleted_at IS NULL
	UNION
	SELECT p.id
	FROM people p, me
	WHERE me.first_name <> '' AND me.last_name <> ''
	  AND lower(p.first_name) = lower(me.first_name) AND lower(p.last_name) = lower(me.last_name)
	  AND p.deleted_at IS NULL
)
SELECT
	p.id,
	EXISTS (
		SELECT 1 FROM person_emails a
		JOIN person_emails b ON lower(b.email) = lower(a.email) AND b.deleted_at IS NULL AND b.person_id = p.id
		WHERE a.person_id = me.id AND a.deleted_at IS NULL
	) AS same_email,
	EXISTS (
		SELECT 1 FROM person_phones a
		JOIN person_phones b ON b.number = a.number AND b.deleted_at IS NULL AND b.person_id = p.id
		WHERE a.person_id = me.id AND a.deleted_at IS NULL
	) AS same_phone,
	(me.first_name <> '' AND me.last_name <> ''
		AND lower(p.first_name) = lower(me.first_name) AND lower(p.last_name) = lower(me.last_name))::boolean AS same_name,
	-- Never null, though either person may have no household.
	COALESCE(p.household_id = me.household_id, false)::boolean AS same_household
FROM candidates c
JOIN people p ON p.id = c.id AND p.deleted_at IS NULL
CROSS JOIN me
WHERE p.id <> me.id
ORDER BY p.id
LIMIT sqlc.arg(max_results);

-- ListConsentEventsOf returns every change of a person's consent, oldest
-- first, to carry them over in a merge.
-- name: ListConsentEventsOf :many
SELECT * FROM consent_events WHERE person_id = $1 ORDER BY occurred_at, id;

-- MergePersonInto deletes a person and records the one they were merged
-- into.
-- name: MergePersonInto :execrows
UPDATE people SET deleted_at = now(), merged_into = sqlc.arg(into_person)::uuid
WHERE id = sqlc.arg(id) AND deleted_at IS NULL;
