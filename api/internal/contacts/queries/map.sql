-- The map (decision 0075). Both queries match people with ListPeople's
-- list filter, the block between the markers, copied exactly so that the
-- map counts whom a list holds; a test keeps the copies equal. Points come
-- from household_points_in, which the geo module publishes (migration
-- 00087): this module never reads its tables.

-- name: MapCells :many
-- The people matched whose household is in the box, counted in square
-- cells of grid degrees, with the average point of those people (which
-- the geo module shows only for a cell of several households). person_ids,
-- when set, keeps only those people (the cases layer).
WITH placed AS (
	SELECT pl.household_id::uuid AS household_id, pl.lon::float8 AS lon, pl.lat::float8 AS lat
	FROM household_points_in(sqlc.arg(west)::float8, sqlc.arg(south)::float8, sqlc.arg(east)::float8, sqlc.arg(north)::float8) AS pl (household_id, lon, lat)
)
SELECT floor(pl.lon / sqlc.arg(grid)::float8)::bigint AS cell_x,
	floor(pl.lat / sqlc.arg(grid)::float8)::bigint AS cell_y,
	count(DISTINCT p.household_id)::bigint AS households,
	count(*)::bigint AS people,
	avg(pl.lon)::float8 AS mean_lon,
	avg(pl.lat)::float8 AS mean_lat
FROM people p
JOIN placed pl ON pl.household_id = p.household_id
WHERE p.deleted_at IS NULL
  AND (sqlc.narg(person_ids)::uuid[] IS NULL OR p.id = ANY(sqlc.narg(person_ids)::uuid[]))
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
GROUP BY 1, 2
ORDER BY 1, 2
LIMIT sqlc.arg(max_cells);

-- name: MapHouseholds :many
-- Up close: the households in the box with the people matched in each,
-- at most max_households households.
WITH placed AS (
	SELECT pl.household_id::uuid AS household_id, pl.lon::float8 AS lon, pl.lat::float8 AS lat
	FROM household_points_in(sqlc.arg(west)::float8, sqlc.arg(south)::float8, sqlc.arg(east)::float8, sqlc.arg(north)::float8) AS pl (household_id, lon, lat)
), matched AS (
	SELECT p.id, p.household_id, p.first_name, p.last_name
	FROM people p
	JOIN placed pl ON pl.household_id = p.household_id
	WHERE p.deleted_at IS NULL
	  AND (sqlc.narg(person_ids)::uuid[] IS NULL OR p.id = ANY(sqlc.narg(person_ids)::uuid[]))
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
), chosen AS (
	SELECT DISTINCT m.household_id FROM matched m ORDER BY m.household_id LIMIT sqlc.arg(max_households)
)
SELECT m.household_id, pl.lon, pl.lat, m.id AS person_id, m.first_name, m.last_name
FROM matched m
JOIN chosen c ON c.household_id = m.household_id
JOIN placed pl ON pl.household_id = m.household_id
ORDER BY m.household_id, lower(m.last_name), lower(m.first_name), m.id;
