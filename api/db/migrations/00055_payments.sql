-- +goose Up

-- Owned by the payments module (decision 0057): each workspace's own
-- Stripe account, the payments it asked for, the monthly payments they
-- started, and the events Stripe sent about them.
--
-- Every table is tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from any. Payers' names and addresses are
-- personal data: never log them. Amounts are in cents, in Canadian
-- dollars.

-- The workspace's Stripe account (a connected account with the full
-- Stripe Dashboard: the money is the workspace's, never Writ's). At most
-- one is connected at a time; one disconnected stays for its history.
CREATE TABLE payment_accounts (
	id                  uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id           uuid NOT NULL REFERENCES tenants (id),
	provider_account_id text NOT NULL UNIQUE CHECK (provider_account_id ~ '^acct_[A-Za-z0-9_]{1,250}$'),
	details_submitted   boolean NOT NULL DEFAULT false,
	charges_enabled     boolean NOT NULL DEFAULT false,
	-- When Stripe said what the two above say: Stripe's events can arrive
	-- out of order, and an older one changes nothing.
	state_at            timestamptz NOT NULL DEFAULT now(),
	connected_by        uuid NOT NULL REFERENCES users (id),
	disconnected_at     timestamptz,
	created_at          timestamptz NOT NULL DEFAULT now(),
	updated_at          timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT payment_accounts_tenant_id_key UNIQUE (tenant_id, id)
);

CREATE UNIQUE INDEX payment_accounts_one_connected ON payment_accounts (tenant_id) WHERE disconnected_at IS NULL;

-- Monthly payments: started by paying a monthly payment's link, ended in
-- Stripe.
CREATE TABLE payment_subscriptions (
	id                       uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id                uuid NOT NULL REFERENCES tenants (id),
	account_id               uuid NOT NULL,
	person_id                uuid,
	provider_subscription_id text NOT NULL CHECK (provider_subscription_id ~ '^sub_[A-Za-z0-9_]{1,250}$'),
	amount_cents             bigint NOT NULL CHECK (amount_cents > 0),
	status                   text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'cancelled')),
	cancelled_at             timestamptz,
	created_at               timestamptz NOT NULL DEFAULT now(),
	updated_at               timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT payment_subscriptions_tenant_id_key UNIQUE (tenant_id, id),
	CONSTRAINT payment_subscriptions_once UNIQUE (tenant_id, provider_subscription_id),
	CONSTRAINT payment_subscriptions_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES payment_accounts (tenant_id, id),
	CONSTRAINT payment_subscriptions_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id)
);

-- A payment asked for (a Checkout link), or a monthly renewal Stripe
-- took. Payer details are what the payer gave Stripe.
CREATE TABLE payments (
	id                  uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id           uuid NOT NULL REFERENCES tenants (id),
	account_id          uuid NOT NULL,
	person_id           uuid,
	kind                text NOT NULL CHECK (kind IN ('one_off', 'monthly')),
	amount_cents        bigint NOT NULL CHECK (amount_cents > 0),
	currency            text NOT NULL DEFAULT 'cad' CHECK (currency = 'cad'),
	description         text NOT NULL CHECK (length(description) BETWEEN 1 AND 200),
	status              text NOT NULL CHECK (status IN ('open', 'processing', 'paid', 'failed', 'expired', 'refunded')),
	refunded_cents      bigint NOT NULL DEFAULT 0,
	checkout_session_id text CHECK (checkout_session_id ~ '^cs_[A-Za-z0-9_]{1,250}$'),
	checkout_url        text CHECK (length(checkout_url) BETWEEN 1 AND 2000),
	expires_at          timestamptz,
	invoice_id          text CHECK (invoice_id ~ '^in_[A-Za-z0-9_]{1,250}$'),
	payment_intent_id   text CHECK (payment_intent_id ~ '^pi_[A-Za-z0-9_]{1,250}$'),
	subscription_id     uuid,
	payer_name          text CHECK (length(payer_name) BETWEEN 1 AND 300),
	payer_email         text CHECK (length(payer_email) BETWEEN 3 AND 320),
	requested_by        uuid REFERENCES users (id),
	paid_at             timestamptz,
	created_at          timestamptz NOT NULL DEFAULT now(),
	updated_at          timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT payments_checkout_once UNIQUE (tenant_id, checkout_session_id),
	CONSTRAINT payments_invoice_once UNIQUE (tenant_id, invoice_id),
	CONSTRAINT payments_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES payment_accounts (tenant_id, id),
	CONSTRAINT payments_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT payments_subscription_fkey FOREIGN KEY (tenant_id, subscription_id) REFERENCES payment_subscriptions (tenant_id, id),
	CONSTRAINT payments_refund_within CHECK (refunded_cents BETWEEN 0 AND amount_cents),
	-- A payment is a link asked for, or a renewal Stripe made.
	CONSTRAINT payments_from_somewhere CHECK (checkout_session_id IS NOT NULL OR invoice_id IS NOT NULL)
);

CREATE INDEX payments_newest ON payments (tenant_id, id DESC);
CREATE INDEX payments_person ON payments (person_id, id DESC) WHERE person_id IS NOT NULL;
CREATE INDEX payments_payment_intent ON payments (tenant_id, payment_intent_id) WHERE payment_intent_id IS NOT NULL;

-- What Stripe sent, kept until a job has worked through it. Its payload
-- holds payers' details, so it is cleared once worked; the rows go after
-- 30 days in the retention purge.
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

ALTER TABLE payment_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_accounts FORCE ROW LEVEL SECURITY;
ALTER TABLE payment_subscriptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_subscriptions FORCE ROW LEVEL SECURITY;
ALTER TABLE payments ENABLE ROW LEVEL SECURITY;
ALTER TABLE payments FORCE ROW LEVEL SECURITY;
ALTER TABLE payment_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_events FORCE ROW LEVEL SECURITY;

CREATE POLICY payment_accounts_tenant_isolation ON payment_accounts
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY payment_subscriptions_tenant_isolation ON payment_subscriptions
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY payments_tenant_isolation ON payments
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY payment_events_tenant_isolation ON payment_events
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON payment_accounts, payment_subscriptions, payments, payment_events TO writ_app;

-- Erasing a person keeps their payments' amounts, which the workspace's
-- books need, but forgets who paid (decision 0021): the purge clears the
-- person and the payer's details. Worked events go in the retention
-- purge.
CREATE POLICY payment_events_purge ON payment_events
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- Stripe's webhook names a connected account, not a workspace: this
-- function says which workspace has it, and nothing else.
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

-- +goose Down
DROP FUNCTION find_payment_account(text);
DROP TABLE payment_events;
DROP TABLE payments;
DROP TABLE payment_subscriptions;
DROP TABLE payment_accounts;
