-- The geo module's queries (decision 0075). household_points,
-- household_districts, place_scans and tenant_ridings are tenant tables:
-- these run inside database.WithTenant or WithSystem and see one tenant.
-- The reference tables (districts, sets, addresses) are the same for
-- everyone. The PostGIS work is in functions of migration 00086.

-- name: Place :one
SELECT lon::float8 AS lon, lat::float8 AS lat, accuracy::text AS accuracy, data_set_id::uuid AS data_set_id
FROM geo_place(sqlc.narg(province)::text, sqlc.narg(municipality)::text, sqlc.narg(street)::text,
	sqlc.narg(number)::text, sqlc.arg(number_int)::integer, sqlc.narg(fsa)::text);

-- name: SetHouseholdPoint :exec
SELECT geo_set_household_point(sqlc.arg(household_id)::uuid, sqlc.narg(lon)::float8, sqlc.narg(lat)::float8,
	sqlc.arg(accuracy)::text, sqlc.arg(address_hash)::bytea, sqlc.narg(data_set_id)::uuid);

-- name: DataChangedAt :one
-- Before any reference data the function says -infinity, which Go's
-- time.Time cannot hold; the epoch stands for it, earlier than any data.
SELECT greatest(geo_data_changed_at(), 'epoch'::timestamptz)::timestamptz AS changed_at;

-- name: GetPlaceScan :one
SELECT * FROM place_scans WHERE tenant_id = current_tenant_id();

-- name: SavePlaceScan :exec
INSERT INTO place_scans (tenant_id, households_seen_until, data_seen_at)
VALUES (current_tenant_id(), sqlc.arg(households_seen_until), sqlc.arg(data_seen_at))
ON CONFLICT (tenant_id) DO UPDATE
SET households_seen_until = EXCLUDED.households_seen_until, data_seen_at = EXCLUDED.data_seen_at;

-- name: Now :one
SELECT now()::timestamptz;

-- name: PointHashes :many
SELECT household_id, address_hash FROM household_points WHERE household_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: GetHouseholdPoint :one
SELECT household_id, accuracy, placed_at FROM household_points WHERE household_id = $1;

-- name: HouseholdDistricts :many
SELECT d.id, d.code, d.name_en, d.name_fr, s.id AS set_id, s.level, s.province, s.name_en AS set_name_en, s.name_fr AS set_name_fr, s.effective_on
FROM household_districts hd
JOIN electoral_districts d ON d.id = hd.district_id
JOIN district_sets s ON s.id = hd.set_id
WHERE hd.household_id = $1
ORDER BY s.level, s.province NULLS FIRST, s.effective_on DESC;

-- name: ListDistrictSets :many
SELECT s.*, (SELECT count(*) FROM electoral_districts d WHERE d.set_id = s.id)::integer AS districts
FROM district_sets s
ORDER BY s.level, s.province NULLS FIRST, s.effective_on DESC, s.id;

-- name: ListDistricts :many
-- One set's districts by name, optionally those whose English or French
-- name contains the pattern (a LIKE pattern, lower case, escaped).
SELECT d.id, d.set_id, d.code, d.name_en, d.name_fr
FROM electoral_districts d
WHERE d.set_id = sqlc.arg(set_id)
  AND (sqlc.narg(pattern)::text IS NULL OR lower(d.name_en) LIKE sqlc.narg(pattern)::text OR lower(d.name_fr) LIKE sqlc.narg(pattern)::text)
ORDER BY lower(d.name_en), d.id
LIMIT 500;

-- name: GetDistrict :one
SELECT d.id, d.code, d.name_en, d.name_fr, s.id AS set_id, s.level, s.province, s.name_en AS set_name_en, s.name_fr AS set_name_fr, s.effective_on
FROM electoral_districts d JOIN district_sets s ON s.id = d.set_id
WHERE d.id = $1;

-- name: GetRiding :one
SELECT tenant_id, district_id::uuid AS district_id FROM tenant_ridings WHERE tenant_id = current_tenant_id() AND district_id IS NOT NULL;

-- name: SetRiding :exec
INSERT INTO tenant_ridings (tenant_id, district_id, chosen_by)
VALUES (current_tenant_id(), sqlc.arg(district_id), sqlc.arg(chosen_by))
ON CONFLICT (tenant_id) DO UPDATE SET district_id = EXCLUDED.district_id, chosen_by = EXCLUDED.chosen_by;

-- name: ClearRiding :execrows
UPDATE tenant_ridings SET district_id = NULL, chosen_by = sqlc.arg(cleared_by) WHERE tenant_id = current_tenant_id() AND district_id IS NOT NULL;

-- name: LatestFederalSet :one
SELECT id FROM district_sets WHERE level = 'federal' ORDER BY effective_on DESC, id DESC LIMIT 1;

-- name: DistrictsOfHouseholds :many
-- The district of one set each household is in, for the export's Riding
-- column.
SELECT hd.household_id, d.name_en, d.name_fr
FROM household_districts hd JOIN electoral_districts d ON d.id = hd.district_id
WHERE hd.set_id = sqlc.arg(set_id) AND hd.household_id = ANY(sqlc.arg(ids)::uuid[]);

-- The loader's queries (cmd/geodata, as writ_owner).

-- name: NewDataSet :one
INSERT INTO geo_data_sets (kind, name, source, licence, published_on) VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: DeleteDataSet :execrows
-- Reference data, not personal data: a set is deleted whole, with its rows
-- (ON DELETE CASCADE), by the loader (writ_owner) alone.
DELETE FROM geo_data_sets WHERE id = $1;

-- name: ListDataSets :many
SELECT id, kind, name, rows_loaded, created_at FROM geo_data_sets ORDER BY created_at, id;

-- name: AddAddresses :one
SELECT geo_add_addresses(sqlc.arg(data_set_id)::uuid, sqlc.arg(province)::text[], sqlc.arg(municipality)::text[], sqlc.arg(street)::text[],
	sqlc.arg(number)::text[], sqlc.arg(number_int)::integer[], sqlc.arg(postal_code)::text[], sqlc.arg(lon)::float8[], sqlc.arg(lat)::float8[])::integer;

-- name: AddPostalArea :exec
SELECT geo_add_postal_area(sqlc.arg(data_set_id)::uuid, sqlc.arg(fsa)::text, sqlc.arg(geojson)::text);

-- name: FindDistrictSet :one
SELECT id FROM district_sets WHERE level = $1 AND province IS NOT DISTINCT FROM sqlc.narg(province)::text AND effective_on = $2;

-- name: NewDistrictSet :one
INSERT INTO district_sets (level, province, name_en, name_fr, effective_on, source, licence)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: AddDistrict :one
SELECT geo_add_district(sqlc.arg(set_id)::uuid, sqlc.arg(code)::text, sqlc.arg(name_en)::text, sqlc.arg(name_fr)::text, sqlc.arg(geojson)::text)::uuid;

-- name: DistrictShape :one
-- No row for an unknown riding.
SELECT x.shape::text AS shape
FROM (SELECT geo_district_shape(sqlc.arg(district_id)::uuid, sqlc.arg(tolerance)::float8) AS shape) x
WHERE x.shape IS NOT NULL;

-- name: DistrictAt :one
-- No row when no riding of the set is at the point.
SELECT x.district_id::uuid AS district_id
FROM (SELECT geo_district_at(sqlc.arg(set_id)::uuid, sqlc.arg(lon)::float8, sqlc.arg(lat)::float8) AS district_id) x
WHERE x.district_id IS NOT NULL;
