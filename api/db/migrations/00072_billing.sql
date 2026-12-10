-- +goose Up

-- Paying for Writ through Stripe Billing (decision 0065, issue #130 part
-- 2). Owned by the billing module: each workspace's Stripe customer on
-- Writ's own Stripe account, its subscriptions, and the events Stripe
-- sent about them. A workspace's billing status stays on tenants, which
-- the tenants module owns; Stripe's events change it only through
-- set_tenant_subscription (migration 00071).
--
-- Every table is tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from any. Nothing here is personal data: the
-- owner's address and card are Stripe's, never Writ's.

-- The workspace's customer on Writ's Stripe account: made the first time
-- an owner subscribes, and kept.
CREATE TABLE billing_customers (
	id                   uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id            uuid NOT NULL UNIQUE REFERENCES tenants (id),
	provider_customer_id text NOT NULL UNIQUE CHECK (provider_customer_id ~ '^cus_[A-Za-z0-9_]{1,250}$'),
	created_by           uuid NOT NULL REFERENCES users (id),
	created_at           timestamptz NOT NULL DEFAULT now(),
	updated_at           timestamptz NOT NULL DEFAULT now()
);

-- A subscription as Stripe last said it was. status is Writ's reading of
-- Stripe's (billing.statusOf); provider_status is Stripe's own.
CREATE TABLE billing_subscriptions (
	id                       uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id                uuid NOT NULL REFERENCES tenants (id),
	provider_subscription_id text NOT NULL CHECK (provider_subscription_id ~ '^sub_[A-Za-z0-9_]{1,250}$'),
	status                   text NOT NULL CHECK (status IN ('pending', 'active', 'past_due', 'ended')),
	provider_status          text NOT NULL CHECK (length(provider_status) BETWEEN 1 AND 50),
	-- The plan, from the price; null for a price BILLING_PRICES does not
	-- name.
	plan                     text CHECK (plan IN ('monthly', 'yearly')),
	current_period_end       timestamptz,
	cancel_at_period_end     boolean NOT NULL DEFAULT false,
	-- When Stripe made the event that said all this: Stripe's events can
	-- arrive out of order, and an older one changes nothing.
	state_at                 timestamptz NOT NULL,
	created_at               timestamptz NOT NULL DEFAULT now(),
	updated_at               timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT billing_subscriptions_once UNIQUE (tenant_id, provider_subscription_id)
);

CREATE TABLE billing_events (
	id                uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id         uuid NOT NULL REFERENCES tenants (id),
	provider_event_id text NOT NULL CHECK (provider_event_id ~ '^evt_[A-Za-z0-9_]{1,250}$'),
	type              text NOT NULL CHECK (length(type) BETWEEN 1 AND 100),
	payload           jsonb,
	processed_at      timestamptz,
	created_at        timestamptz NOT NULL DEFAULT now(),
	updated_at        timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT billing_events_once UNIQUE (tenant_id, provider_event_id),
	CONSTRAINT billing_events_worked_cleared CHECK (processed_at IS NULL OR payload IS NULL)
);

ALTER TABLE billing_customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_customers FORCE ROW LEVEL SECURITY;
ALTER TABLE billing_subscriptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_subscriptions FORCE ROW LEVEL SECURITY;
ALTER TABLE billing_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_events FORCE ROW LEVEL SECURITY;

CREATE POLICY billing_customers_tenant_isolation ON billing_customers
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY billing_subscriptions_tenant_isolation ON billing_subscriptions
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY billing_events_tenant_isolation ON billing_events
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON billing_customers, billing_subscriptions, billing_events TO writ_app;

-- Worked events go in the retention purge.
CREATE POLICY billing_events_purge ON billing_events
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- Stripe's webhook names a customer, not a workspace: this function says
-- which workspace it is, and nothing else.
CREATE POLICY billing_customers_webhook_lookup ON billing_customers
	FOR SELECT TO writ_owner
	USING (provider_customer_id = NULLIF(current_setting('app.billing_customer', true), ''));

-- +goose StatementBegin
CREATE FUNCTION find_billing_customer(p_provider_customer_id text)
RETURNS TABLE (tenant_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_provider_customer_id IS NULL OR p_provider_customer_id !~ '^cus_[A-Za-z0-9_]{1,250}$' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.billing_customer', p_provider_customer_id, true);
	RETURN QUERY
		SELECT c.tenant_id FROM public.billing_customers c
		WHERE c.provider_customer_id = p_provider_customer_id;
	PERFORM set_config('app.billing_customer', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_billing_customer(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_billing_customer(text) TO writ_app;

-- +goose Down
DROP FUNCTION find_billing_customer(text);
DROP TABLE billing_events;
DROP TABLE billing_subscriptions;
DROP TABLE billing_customers;
