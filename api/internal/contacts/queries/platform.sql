-- PlatformPeopleCount runs inside database.WithUser as a platform
-- administrator, for the admin panel (decision 0077); the function
-- checks the caller (migration 00089). A count only.
-- name: PlatformPeopleCount :one
SELECT platform_people_count(sqlc.arg(tenant_id)::uuid)::bigint;
