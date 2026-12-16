-- +goose Up

-- Workspace payments through the workspace's own Helcim account instead
-- of Stripe Connect (decision 0088, issue #239 step 2). Owned by the
-- payments module.
--
-- A Helcim account is connected by an API token the owner pastes: Writ
-- keeps it sealed (AES-GCM under PAYMENTS_TOKEN_KEY, bound to the tenant
-- and the row), with its last four characters to show, and forgets it
-- when disconnected. Helcim has no account id, so provider_account_id may
-- be null. Stripe accounts stay as
-- rows, but the code no longer counts them as connected.

ALTER TABLE payment_accounts
	ALTER COLUMN provider_account_id DROP NOT NULL,
	ADD COLUMN provider text NOT NULL DEFAULT 'stripe' CHECK (provider IN ('stripe', 'helcim')),
	ADD COLUMN token_sealed bytea CHECK (octet_length(token_sealed) BETWEEN 30 AND 1100),
	ADD COLUMN token_hint text CHECK (token_hint ~ '^[A-Za-z0-9._~+/=-]{4}$'),
	ADD CONSTRAINT payment_accounts_provider_shape CHECK (
		(provider = 'stripe' AND provider_account_id IS NOT NULL AND token_sealed IS NULL AND token_hint IS NULL)
		OR (provider = 'helcim' AND provider_account_id IS NULL AND token_hint IS NOT NULL
			AND (token_sealed IS NOT NULL OR disconnected_at IS NOT NULL)));
ALTER TABLE payment_accounts ALTER COLUMN provider DROP DEFAULT;

-- Which processor took the payment, the pay page's language, and the
-- Helcim transaction that paid it (one payment per transaction). A Helcim
-- payment has no Stripe session or invoice.
ALTER TABLE payments
	ADD COLUMN provider text NOT NULL DEFAULT 'stripe' CHECK (provider IN ('stripe', 'helcim')),
	ADD COLUMN language text NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'fr')),
	ADD COLUMN transaction_id text CHECK (transaction_id ~ '^[0-9]{1,20}$'),
	ADD CONSTRAINT payments_transaction_once UNIQUE (tenant_id, transaction_id),
	ADD CONSTRAINT payments_tenant_id_key UNIQUE (tenant_id, id),
	ADD CONSTRAINT payments_helcim_transaction CHECK (provider = 'helcim' OR transaction_id IS NULL);
ALTER TABLE payments DROP CONSTRAINT payments_from_somewhere;
ALTER TABLE payments ADD CONSTRAINT payments_from_somewhere
	CHECK (provider = 'helcim' OR checkout_session_id IS NOT NULL OR invoice_id IS NOT NULL);
ALTER TABLE payments ALTER COLUMN provider DROP DEFAULT;

-- An attempt to pay a link on Helcim's form. Each has its own Helcim
-- invoice number, to find the payment in Helcim if the payer leaves
-- before the page hands the transaction over. The payer's name and email
-- (for a link not for a known person) stay only until it ends: finished
-- with a transaction, or closed when its checkout token can no longer be
-- used.
CREATE TABLE payment_checkouts (
	id             uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id      uuid NOT NULL REFERENCES tenants (id),
	payment_id     uuid NOT NULL,
	-- The Helcim account the attempt was started on: the one whose token
	-- reads its transaction back.
	account_id     uuid NOT NULL,
	invoice_number text NOT NULL CHECK (invoice_number ~ '^WRIT-[0-9A-F]{12}$'),
	payer_name     text CHECK (length(payer_name) BETWEEN 1 AND 300),
	payer_email    text CHECK (length(payer_email) BETWEEN 3 AND 320),
	expires_at     timestamptz NOT NULL,
	finished_at    timestamptz,
	transaction_id text CHECK (transaction_id ~ '^[0-9]{1,20}$'),
	closed_at      timestamptz,
	created_at     timestamptz NOT NULL DEFAULT now(),
	updated_at     timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT payment_checkouts_payment_fkey FOREIGN KEY (tenant_id, payment_id) REFERENCES payments (tenant_id, id),
	CONSTRAINT payment_checkouts_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES payment_accounts (tenant_id, id),
	CONSTRAINT payment_checkouts_invoice_once UNIQUE (tenant_id, invoice_number),
	CONSTRAINT payment_checkouts_finished CHECK ((finished_at IS NULL) = (transaction_id IS NULL)),
	CONSTRAINT payment_checkouts_ended_once CHECK (finished_at IS NULL OR closed_at IS NULL)
);
CREATE INDEX payment_checkouts_payment ON payment_checkouts (tenant_id, payment_id);

ALTER TABLE payment_checkouts ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_checkouts FORCE ROW LEVEL SECURITY;
CREATE POLICY payment_checkouts_tenant_isolation ON payment_checkouts
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, INSERT, UPDATE ON payment_checkouts TO writ_app;

-- +goose Down

DROP TABLE payment_checkouts;
ALTER TABLE payments
	DROP CONSTRAINT payments_helcim_transaction,
	DROP CONSTRAINT payments_from_somewhere,
	DROP CONSTRAINT payments_tenant_id_key,
	DROP CONSTRAINT payments_transaction_once,
	DROP COLUMN transaction_id,
	DROP COLUMN language,
	DROP COLUMN provider;
-- Helcim payments have no Stripe session or invoice; the check holds for
-- new rows only if any are left.
ALTER TABLE payments ADD CONSTRAINT payments_from_somewhere
	CHECK (checkout_session_id IS NOT NULL OR invoice_id IS NOT NULL) NOT VALID;
ALTER TABLE payment_accounts
	DROP CONSTRAINT payment_accounts_provider_shape,
	DROP COLUMN token_hint,
	DROP COLUMN token_sealed,
	DROP COLUMN provider;
-- Helcim accounts have no Stripe id; NOT NULL is checked for new rows only
-- if any are left.
ALTER TABLE payment_accounts ADD CONSTRAINT payment_accounts_provider_account_id_not_null
	CHECK (provider_account_id IS NOT NULL) NOT VALID;
