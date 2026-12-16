-- +goose Up

-- Paying for Writ through Helcim instead of Stripe (decision 0087,
-- issue #239 part 1). Owned by the billing module.
--
-- Helcim's customer codes and subscription ids replace Stripe's, so the
-- shape checks loosen to letters, digits, '-' and '_' (which the
-- stand-in's earlier rows also fit). Helcim sends no events worth
-- keeping, so billing_events goes: billing was never on in a deployed
-- environment (#123). Card checks started on Helcim's form are kept in
-- billing_checkouts, without any token.

ALTER TABLE billing_customers DROP CONSTRAINT billing_customers_provider_customer_id_check;
ALTER TABLE billing_customers ADD CONSTRAINT billing_customers_provider_customer_id_check
	CHECK (provider_customer_id ~ '^[A-Za-z0-9_-]{1,100}$');
-- The card Writ charges, from the last checked transaction, to show the
-- owner: Helcim's brand code and the last four digits, nothing more.
ALTER TABLE billing_customers
	ADD COLUMN card_brand text CHECK (card_brand ~ '^[A-Za-z]{1,10}$'),
	ADD COLUMN card_last4 text CHECK (card_last4 ~ '^[0-9]{4}$');

ALTER TABLE billing_subscriptions DROP CONSTRAINT billing_subscriptions_provider_subscription_id_check;
ALTER TABLE billing_subscriptions ADD CONSTRAINT billing_subscriptions_provider_subscription_id_check
	CHECK (provider_subscription_id ~ '^[A-Za-z0-9_-]{1,100}$');

DROP TABLE billing_events;

-- A card check on Helcim's form: to subscribe to a plan, or to change the
-- card. It can be finished once, before expires_at, by a transaction not
-- used before in the workspace.
CREATE TABLE billing_checkouts (
	id             uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id      uuid NOT NULL REFERENCES tenants (id),
	purpose        text NOT NULL CHECK (purpose IN ('subscribe', 'card')),
	plan           text CHECK (plan IN ('monthly', 'yearly')),
	created_by     uuid NOT NULL REFERENCES users (id),
	expires_at     timestamptz NOT NULL,
	finished_at    timestamptz,
	transaction_id text CHECK (transaction_id ~ '^[A-Za-z0-9_-]{1,64}$'),
	created_at     timestamptz NOT NULL DEFAULT now(),
	updated_at     timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT billing_checkouts_plan CHECK ((purpose = 'subscribe') = (plan IS NOT NULL)),
	CONSTRAINT billing_checkouts_finished CHECK ((finished_at IS NULL) = (transaction_id IS NULL)),
	CONSTRAINT billing_checkouts_transaction_once UNIQUE (tenant_id, transaction_id)
);

ALTER TABLE billing_checkouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_checkouts FORCE ROW LEVEL SECURITY;
CREATE POLICY billing_checkouts_tenant_isolation ON billing_checkouts
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, INSERT, UPDATE ON billing_checkouts TO writ_app;

-- Helcim names a customer by its code.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION find_billing_customer(p_provider_customer_id text)
RETURNS TABLE (tenant_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_provider_customer_id IS NULL OR p_provider_customer_id !~ '^[A-Za-z0-9_-]{1,100}$' THEN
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

-- +goose Down

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION find_billing_customer(p_provider_customer_id text)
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

DROP TABLE billing_checkouts;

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
ALTER TABLE billing_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE billing_events FORCE ROW LEVEL SECURITY;
CREATE POLICY billing_events_tenant_isolation ON billing_events
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, INSERT, UPDATE ON billing_events TO writ_app;
CREATE POLICY billing_events_purge ON billing_events
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- Rows in Helcim's shapes do not fit Stripe's checks; NOT VALID keeps them.
ALTER TABLE billing_subscriptions DROP CONSTRAINT billing_subscriptions_provider_subscription_id_check;
ALTER TABLE billing_subscriptions ADD CONSTRAINT billing_subscriptions_provider_subscription_id_check
	CHECK (provider_subscription_id ~ '^sub_[A-Za-z0-9_]{1,250}$') NOT VALID;

ALTER TABLE billing_customers DROP COLUMN card_last4, DROP COLUMN card_brand;
ALTER TABLE billing_customers DROP CONSTRAINT billing_customers_provider_customer_id_check;
ALTER TABLE billing_customers ADD CONSTRAINT billing_customers_provider_customer_id_check
	CHECK (provider_customer_id ~ '^cus_[A-Za-z0-9_]{1,250}$') NOT VALID;
