-- Households: one postal address each (migration 00013). See people.sql
-- for how these queries are scoped to the tenant.

-- CreateHousehold inserts a household for an address, or returns no row
-- when the tenant already has one at that address (same address_key): the
-- caller then reads that one with FindHouseholdByKey.
-- name: CreateHousehold :one
INSERT INTO households (tenant_id, line1, line2, city, region, postal_code, country, address_key)
VALUES (
	current_tenant_id(), sqlc.arg(line1), sqlc.narg(line2), sqlc.arg(city), sqlc.narg(region),
	sqlc.narg(postal_code), sqlc.arg(country), sqlc.arg(address_key)
)
ON CONFLICT ON CONSTRAINT households_address_key_key DO NOTHING
RETURNING *;

-- name: FindHouseholdByKey :one
SELECT * FROM households WHERE address_key = $1;

-- name: GetHousehold :one
SELECT * FROM households WHERE id = $1;

-- name: GetHouseholdForUpdate :one
SELECT * FROM households WHERE id = $1 FOR UPDATE;

-- name: ListHouseholds :many
SELECT * FROM households WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- ListHouseholdMembers returns the people living in a household, in list
-- order (people.sql), deleted people left out.
-- name: ListHouseholdMembers :many
SELECT id, first_name, last_name FROM people
WHERE household_id = $1 AND deleted_at IS NULL
ORDER BY (last_name = ''), lower(last_name), lower(first_name), id;

-- name: SetHouseholdAddress :one
UPDATE households
SET line1 = sqlc.arg(line1), line2 = sqlc.narg(line2), city = sqlc.arg(city), region = sqlc.narg(region),
	postal_code = sqlc.narg(postal_code), country = sqlc.arg(country), address_key = sqlc.arg(address_key)
WHERE id = sqlc.arg(id)
RETURNING *;

-- MoveHouseholdMembers moves everyone in one household to another,
-- deleted people included, so that someone restored later comes back to
-- where the others went.
-- name: MoveHouseholdMembers :execrows
UPDATE people SET household_id = sqlc.arg(to_household)::uuid
WHERE household_id = sqlc.arg(from_household)::uuid;

-- name: HouseholdsChangedSince :many
-- Households changed at or after since, in (updated_at, id) order after
-- the last one seen, for the geo module's job that places them.
SELECT id, line1, line2, city, region, postal_code, country, updated_at
FROM households
WHERE updated_at >= sqlc.arg(since)::timestamptz
  AND (updated_at, id) > (sqlc.arg(after_updated)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY updated_at, id
LIMIT sqlc.arg(page_size);

-- name: HouseholdAddress :one
SELECT id, line1, line2, city, region, postal_code, country, updated_at FROM households WHERE id = $1;

-- name: DistrictKnown :one
SELECT district_known(sqlc.arg(district_id)::uuid)::boolean;
