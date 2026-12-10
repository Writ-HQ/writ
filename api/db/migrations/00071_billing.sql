-- +goose Up

-- Paying for Writ through Stripe Billing (decision 0065, issue #130 part
-- 2). Owned by the billing module: each workspace's Stripe customer on
-- Writ's own Stripe account, its subscriptions, and the events Stripe
-- sent about them. A workspace's billing status stays on tenants, which
-- the tenants module owns; Stripe's events change it only through
-- set_tenant_subscription, below.
--
-- Every table is tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from any. Nothing here is personal data: the
-- owner's address and card are Stripe's, never Writ's.

-- billing_status gains the statuses a subscription gives: active (paid,
-- or in a trial Stripe holds before the first charge), past_due (a
-- payment failed: read-only once grace_ends_at passes) and ended (the
-- subscription is over: read-only).
ALTER TABLE tenants DROP CONSTRAINT tenants_trial_has_end;
ALTER TABLE tenants DROP CONSTRAINT tenants_billing_status_check;
ALTER TABLE tenants
	ADD COLUMN grace_ends_at timestamptz,
	ADD CONSTRAINT tenants_billing_status_check CHECK (billing_status IN ('comped', 'trial', 'active', 'past_due', 'ended')),
	ADD CONSTRAINT tenants_trial_has_end CHECK ((billing_status = 'trial') = (trial_ends_at IS NOT NULL)),
	ADD CONSTRAINT tenants_past_due_has_grace CHECK ((billing_status = 'past_due') = (grace_ends_at IS NOT NULL));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tenants_reject_billing_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF current_user = 'writ_app' AND (NEW.billing_status IS DISTINCT FROM OLD.billing_status
		OR NEW.trial_ends_at IS DISTINCT FROM OLD.trial_ends_at OR NEW.grace_ends_at IS DISTINCT FROM OLD.grace_ends_at) THEN
		RAISE EXCEPTION 'a tenant''s billing is changed only through set_tenant_billing or set_tenant_subscription' USING ERRCODE = 'insufficient_privilege';
	END IF;
	RETURN NEW;
END
$$;
-- +goose StatementEnd

-- set_tenant_billing, for a platform administrator, still sets only
-- comped or a trial; it now also clears a grace period.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION set_tenant_billing(p_tenant uuid, p_status text, p_trial_ends_at timestamptz, p_reason text)
RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	caller uuid := public.current_user_id();
	was    text := current_setting('app.tenant_id', true);
	changed boolean;
BEGIN
	IF caller IS NULL OR NOT EXISTS (
		SELECT 1 FROM public.users u WHERE u.id = caller AND u.platform_admin AND u.disabled_at IS NULL
	) THEN
		RAISE EXCEPTION 'only a platform administrator may change a workspace''s billing'
			USING ERRCODE = 'insufficient_privilege';
	END IF;
	IF p_reason IS NULL OR length(btrim(p_reason)) = 0 OR length(p_reason) > 200 THEN
		RAISE EXCEPTION 'a reason of 1 to 200 characters is required' USING ERRCODE = 'check_violation';
	END IF;
	IF p_status NOT IN ('comped', 'trial') OR (p_status = 'trial') <> (p_trial_ends_at IS NOT NULL) THEN
		RAISE EXCEPTION 'comped takes no end; a trial needs one' USING ERRCODE = 'check_violation';
	END IF;

	PERFORM set_config('app.tenant_id', p_tenant::text, true);
	UPDATE public.tenants t
	SET billing_status = p_status, trial_ends_at = p_trial_ends_at, grace_ends_at = NULL
	WHERE t.id = p_tenant AND t.deleted_at IS NULL;
	changed := FOUND;
	IF changed THEN
		INSERT INTO public.audit_log (tenant_id, actor_user_id, action, entity_type, entity_id, metadata)
		VALUES (p_tenant, caller, 'tenant.billing_changed', 'tenant', p_tenant,
			jsonb_build_object('status', p_status, 'trial_ends_at', p_trial_ends_at, 'reason', btrim(p_reason)));
	END IF;
	PERFORM set_config('app.tenant_id', coalesce(was, ''), true);
	RETURN changed;
END
$$;
-- +goose StatementEnd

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

-- set_tenant_subscription is how what Stripe says changes the tenant of
-- the transaction's billing status. It is narrow:
--
--   * It sets only active, past_due (with the end of its grace) or ended:
--     never comped or a trial, which only a platform administrator sets.
--   * It changes only the tenant of the transaction, and only one that
--     has a Stripe customer.
--   * It never changes a comped tenant: a platform administrator comped
--     it, and Stripe does not undo that.
--   * A tenant already past due keeps the grace it was given.
--
-- It answers whether the status changed. The billing module records the
-- change in the audit log.
-- +goose StatementBegin
CREATE FUNCTION set_tenant_subscription(p_status text, p_grace_ends_at timestamptz)
RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	tenant uuid := public.current_tenant_id();
	changed boolean;
BEGIN
	IF p_status NOT IN ('active', 'past_due', 'ended') OR (p_status = 'past_due') <> (p_grace_ends_at IS NOT NULL) THEN
		RAISE EXCEPTION 'active or ended take no grace; past_due needs one' USING ERRCODE = 'check_violation';
	END IF;
	IF tenant IS NULL THEN
		RETURN false;
	END IF;
	UPDATE public.tenants t
	SET billing_status = p_status, trial_ends_at = NULL,
		grace_ends_at = CASE WHEN p_status = 'past_due' THEN coalesce(t.grace_ends_at, p_grace_ends_at) END,
		updated_at = now()
	WHERE t.id = tenant AND t.deleted_at IS NULL AND t.billing_status NOT IN ('comped', p_status)
		AND EXISTS (SELECT 1 FROM public.billing_customers c WHERE c.tenant_id = tenant);
	changed := FOUND;
	RETURN changed;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION set_tenant_subscription(text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION set_tenant_subscription(text, timestamptz) TO writ_app;

-- +goose Down
DROP FUNCTION set_tenant_subscription(text, timestamptz);
DROP FUNCTION find_billing_customer(text);
DROP TABLE billing_events;
DROP TABLE billing_subscriptions;
DROP TABLE billing_customers;

UPDATE tenants SET billing_status = 'comped', trial_ends_at = NULL, grace_ends_at = NULL
WHERE billing_status IN ('active', 'past_due', 'ended');

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION set_tenant_billing(p_tenant uuid, p_status text, p_trial_ends_at timestamptz, p_reason text)
RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	caller uuid := public.current_user_id();
	was    text := current_setting('app.tenant_id', true);
	changed boolean;
BEGIN
	IF caller IS NULL OR NOT EXISTS (
		SELECT 1 FROM public.users u WHERE u.id = caller AND u.platform_admin AND u.disabled_at IS NULL
	) THEN
		RAISE EXCEPTION 'only a platform administrator may change a workspace''s billing'
			USING ERRCODE = 'insufficient_privilege';
	END IF;
	IF p_reason IS NULL OR length(btrim(p_reason)) = 0 OR length(p_reason) > 200 THEN
		RAISE EXCEPTION 'a reason of 1 to 200 characters is required' USING ERRCODE = 'check_violation';
	END IF;
	IF p_status NOT IN ('comped', 'trial') OR (p_status = 'trial') <> (p_trial_ends_at IS NOT NULL) THEN
		RAISE EXCEPTION 'comped takes no end; a trial needs one' USING ERRCODE = 'check_violation';
	END IF;

	PERFORM set_config('app.tenant_id', p_tenant::text, true);
	UPDATE public.tenants t
	SET billing_status = p_status, trial_ends_at = p_trial_ends_at
	WHERE t.id = p_tenant AND t.deleted_at IS NULL;
	changed := FOUND;
	IF changed THEN
		INSERT INTO public.audit_log (tenant_id, actor_user_id, action, entity_type, entity_id, metadata)
		VALUES (p_tenant, caller, 'tenant.billing_changed', 'tenant', p_tenant,
			jsonb_build_object('status', p_status, 'trial_ends_at', p_trial_ends_at, 'reason', btrim(p_reason)));
	END IF;
	PERFORM set_config('app.tenant_id', coalesce(was, ''), true);
	RETURN changed;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tenants_reject_billing_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF current_user = 'writ_app' AND (NEW.billing_status IS DISTINCT FROM OLD.billing_status OR NEW.trial_ends_at IS DISTINCT FROM OLD.trial_ends_at) THEN
		RAISE EXCEPTION 'a tenant''s billing is changed only through set_tenant_billing' USING ERRCODE = 'insufficient_privilege';
	END IF;
	RETURN NEW;
END
$$;
-- +goose StatementEnd

ALTER TABLE tenants
	DROP CONSTRAINT tenants_past_due_has_grace,
	DROP CONSTRAINT tenants_billing_status_check,
	DROP COLUMN grace_ends_at,
	ADD CONSTRAINT tenants_billing_status_check CHECK (billing_status IN ('comped', 'trial'));
