-- webhook_endpoints and webhook_deliveries are tenant-scoped. Every query
-- here runs inside database.WithTenant or database.WithSystem for one
-- tenant, or database.WithPurge.

-- name: LockEndpoints :exec
SELECT pg_advisory_xact_lock(hashtextextended('webhook_endpoints:' || current_tenant_id()::text, 0));

-- name: CountLiveEndpoints :one
SELECT count(*) FROM webhook_endpoints WHERE deleted_at IS NULL;

-- name: CreateEndpoint :one
INSERT INTO webhook_endpoints (id, tenant_id, url, description, events, include_personal_data, secret_sealed, created_by)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.arg(url), sqlc.arg(description), sqlc.arg(events)::text[], sqlc.arg(include_personal_data),
	sqlc.arg(secret_sealed), sqlc.arg(created_by))
RETURNING *;

-- GetEndpoint is a live endpoint.
-- name: GetEndpoint :one
SELECT * FROM webhook_endpoints WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- GetEndpointForUpdate is a live endpoint, locked.
-- name: GetEndpointForUpdate :one
SELECT * FROM webhook_endpoints WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- GetAnyEndpoint is an endpoint, removed or not, for a delivery.
-- name: GetAnyEndpoint :one
SELECT * FROM webhook_endpoints WHERE id = sqlc.arg(id);

-- name: EndpointExists :one
SELECT EXISTS (SELECT 1 FROM webhook_endpoints WHERE id = sqlc.arg(id) AND deleted_at IS NULL);

-- ListEndpoints is one page of live endpoints, newest first.
-- name: ListEndpoints :many
SELECT * FROM webhook_endpoints
WHERE deleted_at IS NULL
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000' OR id < sqlc.arg(after)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: UpdateEndpoint :one
UPDATE webhook_endpoints
SET url = sqlc.arg(url), description = sqlc.arg(description), events = sqlc.arg(events)::text[],
	include_personal_data = sqlc.arg(include_personal_data), paused_at = sqlc.narg(paused_at)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: SetEndpointSecret :exec
UPDATE webhook_endpoints SET secret_sealed = sqlc.arg(secret_sealed) WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: DeleteEndpoint :execrows
UPDATE webhook_endpoints SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- SubscribedEndpoints are the live, unpaused endpoints that want an event.
-- name: SubscribedEndpoints :many
SELECT id FROM webhook_endpoints
WHERE deleted_at IS NULL AND paused_at IS NULL AND sqlc.arg(event_type)::text = ANY(events)
ORDER BY id;

-- name: CreateDelivery :one
INSERT INTO webhook_deliveries (tenant_id, endpoint_id, event_type, data, occurred_at)
VALUES (current_tenant_id(), sqlc.arg(endpoint_id), sqlc.arg(event_type), sqlc.arg(data), sqlc.arg(occurred_at))
RETURNING *;

-- name: GetDeliveryForUpdate :one
SELECT * FROM webhook_deliveries WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: RecordAttempt :exec
UPDATE webhook_deliveries
SET status = sqlc.arg(status), attempts = attempts + 1, response_status = sqlc.narg(response_status),
	error = sqlc.narg(error), last_attempt_at = sqlc.arg(at)::timestamptz,
	delivered_at = CASE WHEN sqlc.arg(status)::text = 'succeeded' THEN sqlc.arg(at)::timestamptz END
WHERE id = sqlc.arg(id);

-- name: EndDelivery :exec
UPDATE webhook_deliveries SET status = 'failed', error = sqlc.arg(error)
WHERE id = sqlc.arg(id) AND status = 'pending';

-- ListDeliveries is one page of an endpoint's deliveries from the last 30
-- days, newest first.
-- name: ListDeliveries :many
SELECT * FROM webhook_deliveries
WHERE endpoint_id = sqlc.arg(endpoint_id) AND created_at > now() - interval '30 days'
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000' OR id < sqlc.arg(after)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: DeliveryExists :one
SELECT EXISTS (SELECT 1 FROM webhook_deliveries WHERE endpoint_id = sqlc.arg(endpoint_id) AND id = sqlc.arg(id));

-- name: PurgeDeliveries :execrows
DELETE FROM webhook_deliveries WHERE created_at < sqlc.arg(before);

-- name: PurgeEndpoints :execrows
DELETE FROM webhook_endpoints AS e
WHERE e.deleted_at < sqlc.arg(before)
	AND NOT EXISTS (SELECT 1 FROM webhook_deliveries AS d WHERE d.tenant_id = e.tenant_id AND d.endpoint_id = e.id);
