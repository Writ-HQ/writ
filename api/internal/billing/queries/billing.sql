-- The billing module's queries (decision 0065). Each runs inside
-- database.WithTenant or WithSystem for one tenant.

-- name: GetCustomer :one
SELECT * FROM billing_customers WHERE tenant_id = current_tenant_id();

-- name: InsertCustomer :one
INSERT INTO billing_customers (tenant_id, provider_customer_id, created_by)
VALUES (current_tenant_id(), sqlc.arg(provider_customer_id), sqlc.arg(created_by))
ON CONFLICT (tenant_id) DO NOTHING
RETURNING *;

-- name: ListSubscriptions :many
SELECT * FROM billing_subscriptions ORDER BY state_at DESC, id;

-- name: GetSubscriptionForUpdate :one
SELECT * FROM billing_subscriptions WHERE provider_subscription_id = sqlc.arg(provider_subscription_id) FOR UPDATE;

-- name: InsertSubscription :exec
INSERT INTO billing_subscriptions (tenant_id, provider_subscription_id, status, provider_status, plan,
	current_period_end, cancel_at_period_end, state_at)
VALUES (current_tenant_id(), sqlc.arg(provider_subscription_id), sqlc.arg(status), sqlc.arg(provider_status), sqlc.narg(plan),
	sqlc.narg(current_period_end), sqlc.arg(cancel_at_period_end), sqlc.arg(state_at));

-- name: UpdateSubscription :exec
UPDATE billing_subscriptions SET status = sqlc.arg(status), provider_status = sqlc.arg(provider_status), plan = sqlc.narg(plan),
	current_period_end = sqlc.narg(current_period_end), cancel_at_period_end = sqlc.arg(cancel_at_period_end),
	state_at = sqlc.arg(state_at), updated_at = now()
WHERE id = sqlc.arg(id);

-- name: FindCustomer :one
SELECT tenant_id::uuid AS tenant_id FROM find_billing_customer(sqlc.arg(provider_customer_id)::text);

-- name: InsertEvent :one
INSERT INTO billing_events (tenant_id, provider_event_id, type, payload)
VALUES (current_tenant_id(), sqlc.arg(provider_event_id), sqlc.arg(type), sqlc.arg(payload))
ON CONFLICT (tenant_id, provider_event_id) DO NOTHING
RETURNING id;

-- name: GetEventForUpdate :one
SELECT * FROM billing_events WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: FinishEvent :exec
UPDATE billing_events SET processed_at = now(), payload = NULL, updated_at = now() WHERE id = sqlc.arg(id);
