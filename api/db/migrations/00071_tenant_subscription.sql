-- +goose Up

-- What paying for Writ (decision 0065, issue #130 part 2) changes on
-- tenants, which the tenants module owns: the statuses a subscription
-- gives, the end of a failed payment's grace, and set_tenant_subscription,
-- the one way a subscription changes them. The billing module's own
-- tables are migration 00072.

-- billing_status gains the statuses a subscription gives: active (paid,
-- or in a trial Stripe holds before the first charge), past_due (a
-- payment failed: read-only once grace_ends_at passes) and ended (the
-- subscription is over: read-only). A trial's end is kept when a
-- subscription starts, so that a subscription cancelled before the trial
-- was over gives the rest of the trial back (set_tenant_subscription).
ALTER TABLE tenants DROP CONSTRAINT tenants_trial_has_end;
ALTER TABLE tenants DROP CONSTRAINT tenants_billing_status_check;
ALTER TABLE tenants
	ADD COLUMN grace_ends_at timestamptz,
	ADD CONSTRAINT tenants_billing_status_check CHECK (billing_status IN ('comped', 'trial', 'active', 'past_due', 'ended')),
	ADD CONSTRAINT tenants_trial_has_end CHECK (billing_status <> 'trial' OR trial_ends_at IS NOT NULL),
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

-- set_tenant_subscription is how what Stripe says changes the tenant of
-- the transaction's billing status. Only the billing module calls it, and
-- only for a workspace it holds a Stripe customer for (EventWorker). It is
-- narrow:
--
--   * It sets only active, past_due (with the end of its grace) or ended:
--     never comped, which only a platform administrator sets.
--   * It changes only the tenant of the transaction.
--   * It never changes a comped tenant: a platform administrator comped
--     it, and Stripe does not undo that.
--   * A tenant already past due keeps the grace it was given.
--   * The end of a trial is kept, and ended before that end is the trial
--     again: cancelling before a trial was over does not cut it short.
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
	SET billing_status = s.status,
		grace_ends_at = CASE WHEN s.status = 'past_due' THEN coalesce(t.grace_ends_at, p_grace_ends_at) END,
		updated_at = now()
	FROM (SELECT CASE WHEN p_status = 'ended' AND x.trial_ends_at > now() THEN 'trial' ELSE p_status END AS status
		FROM public.tenants x WHERE x.id = tenant) s
	WHERE t.id = tenant AND t.deleted_at IS NULL AND t.billing_status NOT IN ('comped', s.status);
	changed := FOUND;
	RETURN changed;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION set_tenant_subscription(text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION set_tenant_subscription(text, timestamptz) TO writ_app;

-- +goose Down
DROP FUNCTION set_tenant_subscription(text, timestamptz);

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
	DROP CONSTRAINT tenants_trial_has_end,
	DROP CONSTRAINT tenants_past_due_has_grace,
	DROP CONSTRAINT tenants_billing_status_check,
	DROP COLUMN grace_ends_at,
	ADD CONSTRAINT tenants_billing_status_check CHECK (billing_status IN ('comped', 'trial')),
	ADD CONSTRAINT tenants_trial_has_end CHECK ((billing_status = 'trial') = (trial_ends_at IS NOT NULL));
