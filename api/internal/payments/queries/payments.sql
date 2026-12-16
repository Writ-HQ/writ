-- Queries of the payments module (decision 0057). Every one runs inside a
-- tenant transaction: row-level security keeps them to the tenant.

-- name: GetConnectedAccount :one
-- The workspace's Helcim account (decision 0088). A Stripe account no
-- longer counts.
SELECT * FROM payment_accounts WHERE disconnected_at IS NULL AND provider = 'helcim';

-- name: GetAccount :one
SELECT * FROM payment_accounts WHERE id = sqlc.arg(id);

-- name: ConnectAccount :one
INSERT INTO payment_accounts (id, tenant_id, provider, token_sealed, token_hint, details_submitted, charges_enabled, connected_by)
VALUES (sqlc.arg(id), current_tenant_id(), 'helcim', sqlc.arg(token_sealed), sqlc.arg(token_hint), true, true, sqlc.arg(connected_by))
RETURNING *;

-- name: SetAccountStateByProviderID :execrows
UPDATE payment_accounts SET details_submitted = sqlc.arg(details_submitted), charges_enabled = sqlc.arg(charges_enabled),
	state_at = sqlc.arg(state_at), updated_at = now()
WHERE provider_account_id = sqlc.arg(provider_account_id)::text AND state_at < sqlc.arg(state_at);

-- name: DisconnectAccount :execrows
-- Every live account of the workspace, forgetting Helcim tokens.
UPDATE payment_accounts SET disconnected_at = now(), token_sealed = NULL, charges_enabled = false, updated_at = now()
WHERE disconnected_at IS NULL;

-- name: DisconnectAccountByProviderID :execrows
UPDATE payment_accounts SET disconnected_at = now(), charges_enabled = false, updated_at = now()
WHERE provider_account_id = sqlc.arg(provider_account_id)::text AND disconnected_at IS NULL;

-- name: FindPaymentAccount :one
SELECT tenant_id::uuid AS tenant_id, account_id::uuid AS account_id FROM find_payment_account(sqlc.arg(provider_account_id)::text);

-- name: CreatePayment :one
INSERT INTO payments (id, tenant_id, account_id, person_id, kind, amount_cents, description, status, provider, language,
	expires_at, requested_by, purpose_kind, purpose_id)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), sqlc.arg(kind), sqlc.arg(amount_cents),
	sqlc.arg(description), 'open', 'helcim', sqlc.arg(language), sqlc.arg(expires_at), sqlc.arg(requested_by),
	sqlc.narg(purpose_kind), sqlc.narg(purpose_id))
RETURNING id;

-- name: GetPayment :one
SELECT p.id, p.kind, p.amount_cents, p.currency, p.description, p.status, p.refunded_cents, p.person_id,
	p.payer_name, p.payer_email, p.checkout_url, p.expires_at, p.paid_at, s.status AS subscription_status,
	p.requested_by, p.purpose_kind, p.purpose_id, p.provider, p.language, p.created_at, p.updated_at
FROM payments p LEFT JOIN payment_subscriptions s ON s.id = p.subscription_id
WHERE p.id = sqlc.arg(id);

-- name: ListPayments :many
SELECT p.id, p.kind, p.amount_cents, p.currency, p.description, p.status, p.refunded_cents, p.person_id,
	p.payer_name, p.payer_email, p.checkout_url, p.expires_at, p.paid_at, s.status AS subscription_status,
	p.requested_by, p.purpose_kind, p.purpose_id, p.provider, p.language, p.created_at, p.updated_at
FROM payments p LEFT JOIN payment_subscriptions s ON s.id = p.subscription_id
WHERE (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR p.id < sqlc.arg(after)::uuid)
ORDER BY p.id DESC
LIMIT sqlc.arg(page_size);

-- name: GetPaymentForUpdate :one
SELECT * FROM payments WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: PayPayment :execrows
-- A Helcim payment paid through its pay page (decision 0088); a monthly
-- one with the subscription it starts (decision 0089).
UPDATE payments SET status = 'paid', paid_at = now(), transaction_id = sqlc.arg(transaction_id),
	person_id = sqlc.narg(person_id), payer_name = sqlc.narg(payer_name), payer_email = sqlc.narg(payer_email),
	subscription_id = sqlc.narg(subscription_id), updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'open' AND provider = 'helcim';

-- name: InsertCheckout :one
INSERT INTO payment_checkouts (id, tenant_id, payment_id, account_id, invoice_number, payer_name, payer_email, expires_at)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.arg(payment_id), sqlc.arg(account_id), sqlc.arg(invoice_number),
	sqlc.narg(payer_name), sqlc.narg(payer_email), sqlc.arg(expires_at))
RETURNING *;

-- name: GetCheckout :one
SELECT * FROM payment_checkouts WHERE id = sqlc.arg(id);

-- name: GetCheckoutForUpdate :one
SELECT * FROM payment_checkouts WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: FinishCheckout :execrows
UPDATE payment_checkouts SET finished_at = now(), transaction_id = sqlc.arg(transaction_id), payer_name = NULL, payer_email = NULL,
	updated_at = now()
WHERE id = sqlc.arg(id) AND finished_at IS NULL AND closed_at IS NULL;

-- name: CloseCheckout :execrows
-- An attempt that can no longer be paid: the payer's details go.
UPDATE payment_checkouts SET closed_at = now(), payer_name = NULL, payer_email = NULL, updated_at = now()
WHERE id = sqlc.arg(id) AND finished_at IS NULL AND closed_at IS NULL;

-- name: CloseOpenCheckouts :exec
-- The other attempts of a payment just paid.
UPDATE payment_checkouts SET closed_at = now(), payer_name = NULL, payer_email = NULL, updated_at = now()
WHERE payment_id = sqlc.arg(payment_id) AND finished_at IS NULL AND closed_at IS NULL;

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
-- A monthly payment Stripe started (decision 0057).
INSERT INTO payment_subscriptions (tenant_id, account_id, person_id, provider, provider_subscription_id, amount_cents)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), 'stripe', sqlc.arg(provider_subscription_id)::text,
	sqlc.arg(amount_cents))
ON CONFLICT (tenant_id, provider_subscription_id) DO UPDATE SET updated_at = now()
RETURNING id;

-- name: GetSubscriptionByProviderID :one
SELECT * FROM payment_subscriptions WHERE provider_subscription_id = sqlc.arg(provider_subscription_id)::text;

-- name: CancelSubscription :execrows
UPDATE payment_subscriptions SET status = 'cancelled', cancelled_at = now(), updated_at = now()
WHERE provider_subscription_id = sqlc.arg(provider_subscription_id)::text AND status = 'active';

-- name: InsertRenewal :one
-- A monthly payment Stripe took (decision 0057), until decision 0088's
-- step 4.
INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status, provider, invoice_id,
	payment_intent_id, subscription_id, paid_at, purpose_kind, purpose_id)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), 'monthly', sqlc.arg(amount_cents), sqlc.arg(description),
	'paid', 'stripe', sqlc.arg(invoice_id), sqlc.narg(payment_intent_id), sqlc.arg(subscription_id), now(), sqlc.narg(purpose_kind),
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
-- Whether monthly payments still being taken, or about to be, were asked
-- for the purpose.
SELECT EXISTS (
	SELECT 1 FROM payments p JOIN payment_subscriptions s ON s.id = p.subscription_id
	WHERE p.purpose_kind = sqlc.arg(purpose_kind) AND p.purpose_id = sqlc.arg(purpose_id)
		AND s.status IN ('starting', 'active'));

-- name: MovePurpose :execrows
-- Payments asked for one purpose now count for another of the same kind.
UPDATE payments SET purpose_id = sqlc.arg(to_id), updated_at = now()
WHERE purpose_kind = sqlc.arg(purpose_kind) AND purpose_id = sqlc.arg(from_id);

-- Monthly payments through Helcim (decision 0089).

-- name: StartSubscription :one
-- The subscription a monthly payment just paid starts, before Writ has
-- made it in Helcim.
INSERT INTO payment_subscriptions (tenant_id, account_id, person_id, provider, customer_code, starts_on, amount_cents, status)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), 'helcim', sqlc.narg(customer_code), sqlc.arg(starts_on),
	sqlc.arg(amount_cents), sqlc.arg(status))
RETURNING *;

-- name: GetSubscription :one
SELECT * FROM payment_subscriptions WHERE id = sqlc.arg(id);

-- name: GetSubscriptionForUpdate :one
SELECT * FROM payment_subscriptions WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: SubscriptionStarted :one
-- Writ has made the subscription in Helcim. One the team stopped
-- meanwhile stays stopped, with its id, for the stop job.
UPDATE payment_subscriptions SET provider_subscription_id = sqlc.arg(provider_subscription_id),
	status = CASE WHEN status = 'starting' THEN 'active' ELSE status END, updated_at = now()
WHERE id = sqlc.arg(id) AND provider = 'helcim' AND provider_subscription_id IS NULL
RETURNING *;

-- name: SubscriptionFailed :execrows
UPDATE payment_subscriptions SET status = 'failed', updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'starting';

-- name: StopSubscription :one
-- The team stops monthly payments in Writ; Helcim is told by a job.
UPDATE payment_subscriptions SET status = 'cancelled', cancelled_at = now(), cancelled_by = sqlc.narg(cancelled_by),
	stop_pending = true, updated_at = now()
WHERE id = sqlc.arg(id) AND provider = 'helcim' AND status IN ('starting', 'active')
RETURNING *;

-- name: SubscriptionStopped :exec
-- Helcim takes no more payments on it.
UPDATE payment_subscriptions SET stop_pending = false, updated_at = now() WHERE id = sqlc.arg(id);

-- name: SubscriptionEndedInHelcim :execrows
-- Cancelled in Helcim, not in Writ.
UPDATE payment_subscriptions SET status = 'cancelled', cancelled_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'active';

-- name: LiveHelcimSubscriptions :many
-- What the hourly job reads back from Helcim: subscriptions taking
-- payments, and those stopped in Writ that Helcim has not heard of yet.
SELECT * FROM payment_subscriptions
WHERE provider = 'helcim' AND provider_subscription_id IS NOT NULL AND (status = 'active' OR stop_pending)
ORDER BY id;

-- name: SubscriptionsOfPurpose :many
-- The monthly payments still going, or about to, asked for a purpose.
SELECT DISTINCT s.id FROM payments p JOIN payment_subscriptions s ON s.id = p.subscription_id
WHERE p.purpose_kind = sqlc.arg(purpose_kind) AND p.purpose_id = sqlc.arg(purpose_id)
	AND s.provider = 'helcim' AND s.status IN ('starting', 'active');

-- name: FirstPaymentOfHelcimSubscription :one
SELECT description, language, purpose_kind, purpose_id FROM payments
WHERE subscription_id = sqlc.arg(subscription_id) AND subscription_payment IS NULL
ORDER BY id LIMIT 1;

-- name: InsertHelcimRenewal :one
-- A month Helcim took on a subscription, recorded once.
INSERT INTO payments (tenant_id, account_id, person_id, kind, amount_cents, description, status, provider, language,
	subscription_id, subscription_payment, paid_at, purpose_kind, purpose_id)
VALUES (current_tenant_id(), sqlc.arg(account_id), sqlc.narg(person_id), 'monthly', sqlc.arg(amount_cents), sqlc.arg(description),
	'paid', 'helcim', sqlc.arg(language), sqlc.arg(subscription_id), sqlc.arg(subscription_payment), sqlc.arg(paid_at),
	sqlc.narg(purpose_kind), sqlc.narg(purpose_id))
ON CONFLICT (tenant_id, subscription_id, subscription_payment) DO NOTHING
RETURNING id;

-- name: SetAccountPlan :exec
UPDATE payment_accounts SET plan_id = sqlc.arg(plan_id), updated_at = now() WHERE id = sqlc.arg(id);

-- name: LatestPlanID :one
-- The monthly payment plan Writ made last in the workspace's Helcim
-- accounts: a token made again in the same account can use it.
SELECT plan_id FROM payment_accounts WHERE provider = 'helcim' AND plan_id IS NOT NULL ORDER BY created_at DESC LIMIT 1;
