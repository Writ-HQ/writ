-- +goose Up

-- Monthly payments through the workspace's own Helcim account (decision
-- 0089, issue #239 step 3). Owned by the payments module.
--
-- Paying a monthly link charges the first month on the pay page, as a
-- payment made once does, and Helcim keeps the card on a new customer.
-- Writ then starts a Helcim subscription from the next month on the
-- workspace's own monthly payment plan, which Writ makes the first time
-- it needs one. Helcim sends no events for subscriptions, so a job reads
-- them back every hour and records each month Helcim takes as a payment.

-- The workspace's monthly payment plan in its Helcim account.
ALTER TABLE payment_accounts
	ADD COLUMN plan_id text CHECK (plan_id ~ '^[0-9]{1,20}$');

-- A Helcim subscription is `starting` until Writ has made it in Helcim
-- (provider_subscription_id), `failed` if Helcim never took it, and
-- `cancelled` once stopped: by the team in Writ (cancelled_by, with
-- stop_pending until Helcim has been told), or in Helcim. customer_code
-- is the Helcim customer the first payment kept the card on (none only
-- when Helcim kept it on none, which fails); starts_on is the day of the
-- first payment Helcim takes.
ALTER TABLE payment_subscriptions DROP CONSTRAINT payment_subscriptions_provider_subscription_id_check;
ALTER TABLE payment_subscriptions DROP CONSTRAINT payment_subscriptions_status_check;
ALTER TABLE payment_subscriptions
	ALTER COLUMN provider_subscription_id DROP NOT NULL,
	ADD COLUMN provider text NOT NULL DEFAULT 'stripe' CHECK (provider IN ('stripe', 'helcim')),
	ADD COLUMN customer_code text CHECK (customer_code ~ '^[A-Za-z0-9_-]{1,50}$'),
	ADD COLUMN starts_on date,
	ADD COLUMN cancelled_by uuid REFERENCES users (id),
	ADD COLUMN stop_pending boolean NOT NULL DEFAULT false,
	ADD CONSTRAINT payment_subscriptions_status_check CHECK (status IN ('starting', 'active', 'cancelled', 'failed')),
	ADD CONSTRAINT payment_subscriptions_customer_once UNIQUE (tenant_id, customer_code),
	ADD CONSTRAINT payment_subscriptions_provider_shape CHECK (
		(provider = 'stripe' AND provider_subscription_id IS NOT NULL AND provider_subscription_id ~ '^sub_[A-Za-z0-9_]{1,250}$'
			AND customer_code IS NULL AND starts_on IS NULL AND status IN ('active', 'cancelled'))
		OR (provider = 'helcim' AND starts_on IS NOT NULL AND (customer_code IS NOT NULL OR status = 'failed')
			AND ((provider_subscription_id IS NULL AND status IN ('starting', 'cancelled', 'failed'))
				OR (provider_subscription_id IS NOT NULL AND provider_subscription_id ~ '^[0-9]{1,20}$')))),
	ADD CONSTRAINT payment_subscriptions_stop CHECK (NOT stop_pending OR status = 'cancelled'),
	ADD CONSTRAINT payment_subscriptions_cancelled CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL));
ALTER TABLE payment_subscriptions ALTER COLUMN provider DROP DEFAULT;

-- What the hourly job reads back from Helcim.
CREATE INDEX payment_subscriptions_helcim_live ON payment_subscriptions (tenant_id)
	WHERE provider = 'helcim' AND (status = 'active' OR stop_pending);

-- A month Helcim took on a subscription is a payment of its own,
-- numbered as Helcim numbers the subscription's payments, and recorded
-- once.
ALTER TABLE payments
	ADD COLUMN subscription_payment integer CHECK (subscription_payment > 0),
	ADD CONSTRAINT payments_subscription_payment_once UNIQUE (tenant_id, subscription_id, subscription_payment),
	ADD CONSTRAINT payments_subscription_payment_shape CHECK (
		subscription_payment IS NULL OR (provider = 'helcim' AND kind = 'monthly' AND subscription_id IS NOT NULL));

-- +goose Down

ALTER TABLE payments
	DROP CONSTRAINT payments_subscription_payment_shape,
	DROP CONSTRAINT payments_subscription_payment_once,
	DROP COLUMN subscription_payment;
DROP INDEX payment_subscriptions_helcim_live;
ALTER TABLE payment_subscriptions
	DROP CONSTRAINT payment_subscriptions_cancelled,
	DROP CONSTRAINT payment_subscriptions_stop,
	DROP CONSTRAINT payment_subscriptions_provider_shape,
	DROP CONSTRAINT payment_subscriptions_customer_once,
	DROP CONSTRAINT payment_subscriptions_status_check,
	DROP COLUMN stop_pending,
	DROP COLUMN cancelled_by,
	DROP COLUMN starts_on,
	DROP COLUMN customer_code,
	DROP COLUMN provider;
-- Helcim subscriptions have no Stripe id and other statuses; the checks
-- hold for new rows only if any are left.
ALTER TABLE payment_subscriptions
	ADD CONSTRAINT payment_subscriptions_status_check CHECK (status IN ('active', 'cancelled')) NOT VALID,
	ADD CONSTRAINT payment_subscriptions_provider_subscription_id_check
		CHECK (provider_subscription_id ~ '^sub_[A-Za-z0-9_]{1,250}$') NOT VALID,
	ADD CONSTRAINT payment_subscriptions_provider_subscription_id_not_null
		CHECK (provider_subscription_id IS NOT NULL) NOT VALID;
ALTER TABLE payment_accounts DROP COLUMN plan_id;
