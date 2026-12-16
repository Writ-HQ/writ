-- The billing module's queries (decisions 0065 and 0087). Each runs
-- inside database.WithTenant or WithSystem for one tenant.

-- name: GetCustomer :one
SELECT * FROM billing_customers WHERE tenant_id = current_tenant_id();

-- name: GetCustomerForUpdate :one
SELECT * FROM billing_customers WHERE tenant_id = current_tenant_id() FOR UPDATE;

-- name: InsertCustomer :one
INSERT INTO billing_customers (tenant_id, provider_customer_id, created_by)
VALUES (current_tenant_id(), sqlc.arg(provider_customer_id), sqlc.arg(created_by))
ON CONFLICT (tenant_id) DO NOTHING
RETURNING *;

-- name: SetCard :exec
UPDATE billing_customers SET card_brand = sqlc.narg(card_brand), card_last4 = sqlc.narg(card_last4), updated_at = now()
WHERE tenant_id = current_tenant_id();

-- name: ListSubscriptions :many
SELECT * FROM billing_subscriptions ORDER BY state_at DESC, id;

-- name: GetSubscriptionForUpdate :one
SELECT * FROM billing_subscriptions WHERE provider_subscription_id = sqlc.arg(provider_subscription_id) FOR UPDATE;

-- name: InsertSubscription :exec
INSERT INTO billing_subscriptions (tenant_id, provider_subscription_id, status, provider_status, plan,
	current_period_end, cancel_at_period_end, state_at)
VALUES (current_tenant_id(), sqlc.arg(provider_subscription_id), sqlc.arg(status), sqlc.arg(provider_status), sqlc.narg(plan),
	sqlc.narg(current_period_end), sqlc.arg(cancel_at_period_end), sqlc.arg(state_at))
ON CONFLICT (tenant_id, provider_subscription_id) DO NOTHING;

-- name: UpdateSubscription :exec
UPDATE billing_subscriptions SET status = sqlc.arg(status), provider_status = sqlc.arg(provider_status), plan = sqlc.narg(plan),
	current_period_end = sqlc.narg(current_period_end), cancel_at_period_end = sqlc.arg(cancel_at_period_end), updated_at = now()
WHERE id = sqlc.arg(id);

-- name: FindCustomer :one
SELECT tenant_id::uuid AS tenant_id FROM find_billing_customer(sqlc.arg(provider_customer_id)::text);

-- name: InsertCheckout :one
INSERT INTO billing_checkouts (tenant_id, purpose, plan, created_by, expires_at)
VALUES (current_tenant_id(), sqlc.arg(purpose), sqlc.narg(plan), sqlc.arg(created_by), sqlc.arg(expires_at))
RETURNING *;

-- name: GetCheckout :one
SELECT * FROM billing_checkouts WHERE id = sqlc.arg(id);

-- name: GetCheckoutForUpdate :one
SELECT * FROM billing_checkouts WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: TransactionUsed :one
SELECT EXISTS (SELECT 1 FROM billing_checkouts WHERE transaction_id = sqlc.arg(transaction_id)::text) AS used;

-- name: FinishCheckout :exec
UPDATE billing_checkouts SET finished_at = now(), transaction_id = sqlc.arg(transaction_id), updated_at = now()
WHERE id = sqlc.arg(id) AND finished_at IS NULL;
