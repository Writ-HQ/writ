-- +goose Up

-- The 14-day free trial (decision 0064, issue #130). A tenant is either
-- comped (no trial, never read-only: the pilot and every workspace made
-- before this) or on a trial that ends at trial_ends_at. A trial that has
-- ended makes the workspace read-only; the API decides that from these
-- two columns (tenants.Billing). Billing by Stripe adds statuses later.

ALTER TABLE tenants
	ADD COLUMN billing_status text NOT NULL DEFAULT 'comped' CHECK (billing_status IN ('comped', 'trial')),
	ADD COLUMN trial_ends_at timestamptz,
	ADD CONSTRAINT tenants_trial_has_end CHECK ((billing_status = 'trial') = (trial_ends_at IS NOT NULL));

-- The API sets a new tenant's trial when it creates it. After that, the
-- API role may not change the trial: only set_tenant_billing, below, as
-- writ_owner, for a platform administrator.
-- +goose StatementBegin
CREATE FUNCTION tenants_reject_billing_change() RETURNS trigger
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

CREATE TRIGGER tenants_billing_is_guarded
	BEFORE UPDATE ON tenants
	FOR EACH ROW
	EXECUTE FUNCTION tenants_reject_billing_change();

-- set_tenant_billing lets a platform administrator comp a workspace or
-- put it on a trial ending at a given time (to extend one, or start one
-- again), without database access. It is narrow, like set_account_disabled:
--
--   * Only a platform administrator whose account is not locked may use it.
--   * It changes one live tenant's billing_status and trial_ends_at and
--     nothing else, and records who did it and why in that tenant's audit
--     log, which its owners read.
--   * It answers whether the tenant was found, and nothing about it.
-- +goose StatementBegin
CREATE FUNCTION set_tenant_billing(p_tenant uuid, p_status text, p_trial_ends_at timestamptz, p_reason text)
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

REVOKE ALL ON FUNCTION set_tenant_billing(uuid, text, timestamptz, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION set_tenant_billing(uuid, text, timestamptz, text) TO writ_app;

-- trial_notices records each email about a trial (days left, ended), so
-- each goes at most once for a trial however often the daily job runs.
-- A new trial end (set_tenant_billing) is a new trial with its own notices.
CREATE TABLE trial_notices (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	kind          text NOT NULL CHECK (kind IN ('days_7', 'days_2', 'ended')),
	trial_ends_at timestamptz NOT NULL,
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	UNIQUE (tenant_id, kind, trial_ends_at)
);

ALTER TABLE trial_notices ENABLE ROW LEVEL SECURITY;
ALTER TABLE trial_notices FORCE ROW LEVEL SECURITY;

CREATE POLICY trial_notices_tenant ON trial_notices
	USING (tenant_id = current_tenant_id())
	WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT ON trial_notices TO writ_app;

-- The daily job finds the trials to write about before it knows any
-- tenant: this function says only which live tenants are on a trial and
-- when it ends.
CREATE POLICY tenants_trial_scan ON tenants
	FOR SELECT TO writ_owner
	USING (current_setting('app.trial_scan', true) = 'on');

-- +goose StatementBegin
CREATE FUNCTION tenants_on_trial()
RETURNS TABLE (tenant_id uuid, trial_ends_at timestamptz)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	PERFORM set_config('app.trial_scan', 'on', true);
	RETURN QUERY
		SELECT t.id, t.trial_ends_at FROM public.tenants t
		WHERE t.billing_status = 'trial' AND t.deleted_at IS NULL
		ORDER BY t.id;
	PERFORM set_config('app.trial_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION tenants_on_trial() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION tenants_on_trial() TO writ_app;

-- A scheduled mailing or post that falls due while the workspace is
-- read-only is not sent: it says why.
ALTER TABLE mailings DROP CONSTRAINT mailings_schedule_failure_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_schedule_failure_check
	CHECK (schedule_failure IN ('not_allowed', 'no_settings', 'list_gone', 'no_recipients', 'audience_too_small', 'read_only'));
ALTER TABLE social_posts DROP CONSTRAINT social_posts_failure_check;
ALTER TABLE social_posts ADD CONSTRAINT social_posts_failure_check
	CHECK (failure IN ('rejected', 'disconnected', 'unknown', 'read_only'));

-- +goose Down
ALTER TABLE social_posts DROP CONSTRAINT social_posts_failure_check;
ALTER TABLE social_posts ADD CONSTRAINT social_posts_failure_check
	CHECK (failure IN ('rejected', 'disconnected', 'unknown'));
ALTER TABLE mailings DROP CONSTRAINT mailings_schedule_failure_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_schedule_failure_check
	CHECK (schedule_failure IN ('not_allowed', 'no_settings', 'list_gone', 'no_recipients', 'audience_too_small'));
DROP FUNCTION tenants_on_trial();
DROP POLICY tenants_trial_scan ON tenants;
DROP TABLE trial_notices;
DROP FUNCTION set_tenant_billing(uuid, text, timestamptz, text);
DROP TRIGGER tenants_billing_is_guarded ON tenants;
DROP FUNCTION tenants_reject_billing_change();
ALTER TABLE tenants
	DROP CONSTRAINT tenants_trial_has_end,
	DROP COLUMN trial_ends_at,
	DROP COLUMN billing_status;
