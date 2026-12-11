-- api_keys and api_key_uses are tenant-scoped. Every query here runs
-- inside database.WithTenant, except FindAPIKey, which runs before the
-- tenant is known and goes through the find_api_key function.

-- FindAPIKey finds a live key by the hash of its secret, in any tenant.
-- name: FindAPIKey :one
SELECT f.api_key_id::uuid AS api_key_id, f.tenant_id::uuid AS tenant_id, f.user_id::uuid AS user_id, f.role::text AS role
FROM find_api_key(sqlc.arg(secret_hash)::bytea) AS f;

-- name: CreateAPIKey :one
INSERT INTO api_keys (tenant_id, user_id, name, role, prefix, secret_hash, expires_at)
VALUES (current_tenant_id(), sqlc.arg(user_id), sqlc.arg(name), sqlc.arg(role), sqlc.arg(prefix), sqlc.arg(secret_hash), sqlc.narg(expires_at))
RETURNING *;

-- CountLiveAPIKeys counts the keys neither revoked nor expired, under a
-- lock on the tenant's keys so that two requests cannot both pass the
-- limit.
-- name: CountLiveAPIKeys :one
SELECT count(*) FROM api_keys
WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now());

-- name: LockAPIKeys :exec
SELECT pg_advisory_xact_lock(hashtextextended('api_keys:' || current_tenant_id()::text, 0));

-- name: GetAPIKey :one
SELECT * FROM api_keys WHERE id = sqlc.arg(id);

-- name: APIKeyExists :one
SELECT EXISTS (SELECT 1 FROM api_keys WHERE id = sqlc.arg(id));

-- ListAPIKeys is one page of keys, newest first, after the cursor's key.
-- name: ListAPIKeys :many
SELECT * FROM api_keys
WHERE sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000' OR id < sqlc.arg(after)::uuid
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- RequestsSince sums each key's requests from a day on.
-- name: RequestsSince :many
SELECT api_key_id, sum(requests)::bigint AS requests FROM api_key_uses
WHERE api_key_id = ANY(sqlc.arg(ids)::uuid[]) AND day >= sqlc.arg(since)::date
GROUP BY api_key_id;

-- name: RevokeAPIKey :execrows
UPDATE api_keys SET revoked_at = now(), revoked_by = sqlc.arg(revoked_by)
WHERE id = sqlc.arg(id) AND revoked_at IS NULL;

-- TouchAPIKey notes that a key was used, at most once a minute.
-- name: TouchAPIKey :exec
UPDATE api_keys SET last_used_at = now()
WHERE id = sqlc.arg(id) AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- CountAPIKeyUse adds a request to the key's count for the day.
-- name: CountAPIKeyUse :exec
INSERT INTO api_key_uses (tenant_id, api_key_id, day, requests)
VALUES (current_tenant_id(), sqlc.arg(api_key_id), (now() AT TIME ZONE 'UTC')::date, 1)
ON CONFLICT (tenant_id, api_key_id, day) DO UPDATE SET requests = api_key_uses.requests + 1;

-- PurgeUses removes the per-day request counts from before the day given
-- (decision 0056). Only the purge tool runs it, as writ_owner, while
-- purging.
-- name: PurgeUses :execrows
DELETE FROM api_key_uses WHERE day < sqlc.arg(before)::date;
