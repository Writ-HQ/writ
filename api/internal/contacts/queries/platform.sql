-- PlatformPeopleCount runs inside database.WithUser as a platform
-- administrator, for the admin panel (decision 0076); the function
-- checks the caller (migration 00086). A count only.
-- name: PlatformPeopleCount :one
SELECT platform_people_count(sqlc.arg(tenant_id)::uuid)::bigint;
