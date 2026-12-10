-- Queries of the payments module (decision 0057). Every one runs inside a
-- tenant transaction: row-level security keeps them to the tenant.

-- name: GetConnectedAccount :one
SELECT * FROM payment_accounts WHERE disconnected_at IS NULL;

-- name: CreateAccount :one
INSERT INTO payment_accounts (tenant_id, provider_account_id, connected_by)
VALUES (current_tenant_id(), sqlc.arg(provider_account_id), sqlc.arg(connected_by))
RETURNING *;

-- name: SetAccountState :one
UPDATE payment_accounts SET details_submitted = sqlc.arg(details_submitted), charges_enabled = sqlc.arg(charges_enabled),
	state_at = now(), updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetAccountStateByProviderID :execrows
UPDATE payment_accounts SET details_submitted = sqlc.arg(details_submitted), charges_enabled = sqlc.arg(charges_enabled),
	state_at = sqlc.arg(state_at), updated_at = now()
WHERE provider_account_id = sqlc.arg(provider_account_id) AND state_at < sqlc.arg(state_at);

-- name: DisconnectAccount :execrows
UPDATE payment_accounts SET disconnected_at = now(), updated_at = now()
WHERE disconnected_at IS NULL;

-- name: DisconnectAccountByProviderID :execrows
UPDATE payment_accounts SET disconnected_at = now(), charges_enabled = false, updated_at = now()
WHERE provider_account_id = sqlc.arg(provider_account_id) AND disconnected_at IS NULL;

-- name: FindPaymentAccount :one
SELECT tenant_id::uuid AS tenant_id, account_id::uuid AS account_id FROM find_payment_account(sqlc.arg(provider_account_id)::text);

-- name: CreatePayment :one
INSERT INTO payments (id, tenant_id, account_id, person_id, kind, amount_cents, description, status,
	checkout_session_id, checkout_url, expires_at, requested_by, purpose_kind, purpose_id)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), sqlc.arg(kind), sqlc.arg(amount_cents),
	sqlc.arg(description), 'open', sqlc.arg(checkout_session_id), sqlc.arg(checkout_url), sqlc.arg(expires_at), sqlc.arg(requested_by),
	sqlc.narg(purpose_kind), sqlc.narg(purpose_id))
RETURNING id;

-- name: GetPayment :one
SELECT p.id, p.kind, p.amount_cents, p.currency, p.description, p.status, p.refunded_cents, p.person_id,
	p.payer_name, p.payer_email, p.checkout_url, p.expires_at, p.paid_at, s.status AS subscription_status,
	p.requested_by, p.purpose_kind, p.purpose_id, p.created_at, p.updated_at
FROM payments p LEFT JOIN payment_subscriptions s ON s.id = p.subscription_id
WHERE p.id = sqlc.arg(id);

-- name: ListPayments :many
SELECT p.id, p.kind, p.amount_cents, p.currency, p.description, p.status, p.refunded_cents, p.person_id,
	p.payer_name, p.payer_email, p.checkout_url, p.expires_at, p.paid_at, s.status AS subscription_status,
	p.requested_by, p.purpose_kind, p.purpose_id, p.created_at, p.updated_at
FROM payments p LEFT JOIN payment_subscriptions s ON s.id = p.subscription_id
WHERE (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR p.id < sqlc.arg(after)::uuid)
ORDER BY p.id DESC
LIMIT sqlc.arg(page_size);

-- name: GetPaymentByCheckoutForUpdate :one
SELECT * FROM payments WHERE checkout_session_id = sqlc.arg(checkout_session_id) FOR UPDATE;

-- name: CompletePayment :exec
UPDATE payments SET status = sqlc.arg(status), payment_intent_id = coalesce(sqlc.narg(payment_intent_id), payment_intent_id),
	invoice_id = coalesce(sqlc.narg(invoice_id), invoice_id), subscription_id = coalesce(sqlc.narg(subscription_id), subscription_id),
	person_id = sqlc.narg(person_id), payer_name = sqlc.narg(payer_name), payer_email = sqlc.narg(payer_email),
	paid_at = CASE WHEN sqlc.arg(status) = 'paid' THEN coalesce(paid_at, now()) ELSE paid_at END,
	checkout_url = NULL, updated_at = now()
WHERE id = sqlc.arg(id);

-- name: SetPaymentStatus :execrows
UPDATE payments SET status = sqlc.arg(status), checkout_url = NULL,
	paid_at = CASE WHEN sqlc.arg(status) = 'paid' THEN coalesce(paid_at, now()) ELSE paid_at END, updated_at = now()
WHERE checkout_session_id = sqlc.arg(checkout_session_id) AND status = ANY(sqlc.arg(from_statuses)::text[]);

-- name: CreateSubscription :one
INSERT INTO payment_subscriptions (tenant_id, account_id, person_id, provider_subscription_id, amount_cents)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), sqlc.arg(provider_subscription_id), sqlc.arg(amount_cents))
ON CONFLICT (tenant_id, provider_subscription_id) DO UPDATE SET updated_at = now()
RETURNING id;

-- name: GetSubscriptionByProviderID :one
SELECT * FROM payment_subscriptions WHERE provider_subscription_id = sqlc.arg(provider_subscription_id);

-- name: CancelSubscription :execrows
UPDATE payment_subscriptions SET status = 'cancelled', cancelled_at = now(), updated_at = now()
WHERE provider_subscription_id = sqlc.arg(provider_subscription_id) AND status = 'active';

-- name: InsertRenewal :one
INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status, invoice_id,
	payment_intent_id, subscription_id, paid_at, purpose_kind, purpose_id)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), 'monthly', sqlc.arg(amount_cents), sqlc.arg(description),
	'paid', sqlc.arg(invoice_id), sqlc.narg(payment_intent_id), sqlc.arg(subscription_id), now(), sqlc.narg(purpose_kind),
	sqlc.narg(purpose_id))
ON CONFLICT (tenant_id, invoice_id) DO NOTHING
RETURNING id;

-- name: FirstPaymentOfSubscription :one
SELECT description, purpose_kind, purpose_id FROM payments WHERE subscription_id = sqlc.arg(subscription_id) ORDER BY id LIMIT 1;

-- name: RecordRefund :one
UPDATE payments SET refunded_cents = least(sqlc.arg(refunded_cents)::bigint, amount_cents),
	status = CASE WHEN sqlc.arg(refunded_cents)::bigint >= amount_cents THEN 'refunded' ELSE status END, updated_at = now()
WHERE payment_intent_id = sqlc.arg(payment_intent_id) AND status IN ('paid', 'refunded')
	AND refunded_cents < least(sqlc.arg(refunded_cents)::bigint, amount_cents)
RETURNING id, refunded_cents, amount_cents;

-- name: InsertEvent :one
INSERT INTO payment_events (tenant_id, provider_event_id, type, payload)
VALUES (current_tenant_id(), sqlc.arg(provider_event_id), sqlc.arg(type), sqlc.arg(payload))
ON CONFLICT (tenant_id, provider_event_id) DO NOTHING
RETURNING id;

-- name: GetEventForUpdate :one
SELECT * FROM payment_events WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: FinishEvent :exec
UPDATE payment_events SET processed_at = now(), payload = NULL, updated_at = now() WHERE id = sqlc.arg(id);

-- name: MovePersonPayments :exec
UPDATE payments SET person_id = sqlc.arg(to_person), updated_at = now() WHERE person_id = sqlc.arg(from_person);

-- name: MovePersonSubscriptions :exec
UPDATE payment_subscriptions SET person_id = sqlc.arg(to_person), updated_at = now() WHERE person_id = sqlc.arg(from_person);

-- name: PurposeHasActiveSubscription :one
-- Whether monthly payments still being taken were asked for the purpose.
SELECT EXISTS (
	SELECT 1 FROM payments p JOIN payment_subscriptions s ON s.id = p.subscription_id
	WHERE p.purpose_kind = sqlc.arg(purpose_kind) AND p.purpose_id = sqlc.arg(purpose_id) AND s.status = 'active');

-- name: MovePurpose :execrows
-- Payments asked for one purpose now count for another of the same kind.
UPDATE payments SET purpose_id = sqlc.arg(to_id), updated_at = now()
WHERE purpose_kind = sqlc.arg(purpose_kind) AND purpose_id = sqlc.arg(from_id);
