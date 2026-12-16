-- Payments are Helcim's only (step 4 of issue #239, decision 0090).
-- Payments never ran with Stripe in a deployed environment, so Stripe's
-- rows can only be in development databases: they go, with the events
-- table, the webhook's lookup function and every column Stripe needed
-- (a Helcim link is worked out from its token, so checkout_url too).
-- The provider columns go too: every payment, subscription and account
-- is Helcim's.

-- +goose Up

-- writ_owner is under the policies too (FORCE ROW LEVEL SECURITY), and
-- these deletes cross workspaces: the owner lifts FORCE for its own
-- deletes only, inside this transaction.
ALTER TABLE payments NO FORCE ROW LEVEL SECURITY;
ALTER TABLE payment_subscriptions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE payment_accounts NO FORCE ROW LEVEL SECURITY;
DELETE FROM payments WHERE provider = 'stripe';
DELETE FROM payment_subscriptions WHERE provider = 'stripe';
DELETE FROM payment_accounts WHERE provider = 'stripe';
ALTER TABLE payments FORCE ROW LEVEL SECURITY;
ALTER TABLE payment_subscriptions FORCE ROW LEVEL SECURITY;
ALTER TABLE payment_accounts FORCE ROW LEVEL SECURITY;

DROP FUNCTION find_payment_account(text);
DROP POLICY payment_accounts_webhook_lookup ON payment_accounts;
DROP TABLE payment_events;

ALTER TABLE payments
	DROP CONSTRAINT payments_from_somewhere,
	DROP CONSTRAINT payments_helcim_transaction,
	DROP CONSTRAINT payments_subscription_payment_shape,
	DROP COLUMN checkout_session_id,
	DROP COLUMN checkout_url,
	DROP COLUMN invoice_id,
	DROP COLUMN payment_intent_id,
	DROP COLUMN provider,
	ADD CONSTRAINT payments_subscription_payment_shape CHECK (
		subscription_payment IS NULL OR (kind = 'monthly' AND subscription_id IS NOT NULL));

DROP INDEX payment_subscriptions_helcim_live;
ALTER TABLE payment_subscriptions
	DROP CONSTRAINT payment_subscriptions_provider_shape,
	DROP COLUMN provider,
	ADD CONSTRAINT payment_subscriptions_shape CHECK (
		starts_on IS NOT NULL AND (customer_code IS NOT NULL OR status = 'failed')
		AND ((provider_subscription_id IS NULL AND status IN ('starting', 'cancelled', 'failed'))
			OR (provider_subscription_id IS NOT NULL AND provider_subscription_id ~ '^[0-9]{1,20}$')));
CREATE INDEX payment_subscriptions_live ON payment_subscriptions (tenant_id) WHERE status = 'active' OR stop_pending;

ALTER TABLE payment_accounts
	DROP CONSTRAINT payment_accounts_provider_shape,
	DROP COLUMN provider_account_id,
	DROP COLUMN details_submitted,
	DROP COLUMN charges_enabled,
	DROP COLUMN state_at,
	DROP COLUMN provider,
	ALTER COLUMN token_hint SET NOT NULL,
	ADD CONSTRAINT payment_accounts_token_while_connected CHECK (token_sealed IS NOT NULL OR disconnected_at IS NOT NULL);

-- +goose Down
-- Brings back the columns, the events table and the lookup function, for
-- the code before this migration. Stripe's deleted rows stay gone.

ALTER TABLE payment_accounts
	DROP CONSTRAINT payment_accounts_token_while_connected,
	ALTER COLUMN token_hint DROP NOT NULL,
	ADD COLUMN provider text NOT NULL DEFAULT 'helcim' CHECK (provider IN ('stripe', 'helcim')),
	ADD COLUMN state_at timestamptz NOT NULL DEFAULT now(),
	ADD COLUMN charges_enabled boolean NOT NULL DEFAULT false,
	ADD COLUMN details_submitted boolean NOT NULL DEFAULT false,
	ADD COLUMN provider_account_id text UNIQUE CHECK (provider_account_id ~ '^acct_[A-Za-z0-9_]{1,250}$'),
	ADD CONSTRAINT payment_accounts_provider_shape CHECK (
		(provider = 'stripe' AND provider_account_id IS NOT NULL AND token_sealed IS NULL AND token_hint IS NULL)
		OR (provider = 'helcim' AND provider_account_id IS NULL AND token_hint IS NOT NULL
			AND (token_sealed IS NOT NULL OR disconnected_at IS NOT NULL)));
ALTER TABLE payment_accounts ALTER COLUMN provider DROP DEFAULT;
ALTER TABLE payment_accounts NO FORCE ROW LEVEL SECURITY;
UPDATE payment_accounts SET charges_enabled = true, details_submitted = true WHERE disconnected_at IS NULL;
ALTER TABLE payment_accounts FORCE ROW LEVEL SECURITY;

DROP INDEX payment_subscriptions_live;
ALTER TABLE payment_subscriptions
	DROP CONSTRAINT payment_subscriptions_shape,
	ADD COLUMN provider text NOT NULL DEFAULT 'helcim' CHECK (provider IN ('stripe', 'helcim')),
	ADD CONSTRAINT payment_subscriptions_provider_shape CHECK (
		(provider = 'stripe' AND provider_subscription_id IS NOT NULL AND provider_subscription_id ~ '^sub_[A-Za-z0-9_]{1,250}$'
			AND customer_code IS NULL AND starts_on IS NULL AND status IN ('active', 'cancelled'))
		OR (provider = 'helcim' AND starts_on IS NOT NULL AND (customer_code IS NOT NULL OR status = 'failed')
			AND ((provider_subscription_id IS NULL AND status IN ('starting', 'cancelled', 'failed'))
				OR (provider_subscription_id IS NOT NULL AND provider_subscription_id ~ '^[0-9]{1,20}$'))));
ALTER TABLE payment_subscriptions ALTER COLUMN provider DROP DEFAULT;
CREATE INDEX payment_subscriptions_helcim_live ON payment_subscriptions (tenant_id)
	WHERE provider = 'helcim' AND (status = 'active' OR stop_pending);

ALTER TABLE payments
	DROP CONSTRAINT payments_subscription_payment_shape,
	ADD COLUMN provider text NOT NULL DEFAULT 'helcim' CHECK (provider IN ('stripe', 'helcim')),
	ADD COLUMN payment_intent_id text CHECK (payment_intent_id ~ '^pi_[A-Za-z0-9_]{1,250}$'),
	ADD COLUMN invoice_id text CHECK (invoice_id ~ '^in_[A-Za-z0-9_]{1,250}$'),
	ADD COLUMN checkout_session_id text CHECK (checkout_session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
	ADD COLUMN checkout_url text CHECK (length(checkout_url) BETWEEN 1 AND 2000),
	ADD CONSTRAINT payments_checkout_once UNIQUE (tenant_id, checkout_session_id),
	ADD CONSTRAINT payments_invoice_once UNIQUE (tenant_id, invoice_id),
	ADD CONSTRAINT payments_helcim_transaction CHECK (provider = 'helcim' OR transaction_id IS NULL),
	ADD CONSTRAINT payments_from_somewhere
		CHECK (provider = 'helcim' OR checkout_session_id IS NOT NULL OR invoice_id IS NOT NULL),
	ADD CONSTRAINT payments_subscription_payment_shape CHECK (
		subscription_payment IS NULL OR (provider = 'helcim' AND kind = 'monthly' AND subscription_id IS NOT NULL));
ALTER TABLE payments ALTER COLUMN provider DROP DEFAULT;
CREATE INDEX payments_payment_intent ON payments (tenant_id, payment_intent_id) WHERE payment_intent_id IS NOT NULL;

CREATE TABLE payment_events (
	id                uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id         uuid NOT NULL REFERENCES tenants (id),
	provider_event_id text NOT NULL CHECK (provider_event_id ~ '^evt_[A-Za-z0-9_]{1,250}$'),
	type              text NOT NULL CHECK (length(type) BETWEEN 1 AND 100),
	payload           jsonb,
	processed_at      timestamptz,
	created_at        timestamptz NOT NULL DEFAULT now(),
	updated_at        timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT payment_events_once UNIQUE (tenant_id, provider_event_id),
	CONSTRAINT payment_events_worked_cleared CHECK (processed_at IS NULL OR payload IS NULL)
);
ALTER TABLE payment_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_events FORCE ROW LEVEL SECURITY;
CREATE POLICY payment_events_tenant_isolation ON payment_events
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY payment_events_purge ON payment_events
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());
GRANT SELECT, INSERT, UPDATE ON payment_events TO writ_app;

CREATE POLICY payment_accounts_webhook_lookup ON payment_accounts
	FOR SELECT TO writ_owner
	USING (provider_account_id = NULLIF(current_setting('app.payment_account', true), ''));

-- +goose StatementBegin
CREATE FUNCTION find_payment_account(p_provider_account_id text)
RETURNS TABLE (tenant_id uuid, account_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_provider_account_id IS NULL OR p_provider_account_id !~ '^acct_[A-Za-z0-9_]{1,250}$' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.payment_account', p_provider_account_id, true);
	RETURN QUERY
		SELECT a.tenant_id, a.id FROM public.payment_accounts a
		WHERE a.provider_account_id = p_provider_account_id;
	PERFORM set_config('app.payment_account', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_payment_account(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_payment_account(text) TO writ_app;
