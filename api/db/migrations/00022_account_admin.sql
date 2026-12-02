-- +goose Up

-- Platform administrators lock and unlock accounts through the API
-- (docs/decisions/0021), so that shutting someone out of Writ needs no
-- database access. Locking sets users.disabled_at, the kill switch of
-- migration 00009, which the API checks on every request.
--
-- The API role still cannot change disabled_at. It calls
-- set_account_disabled, which runs as writ_owner (SECURITY DEFINER) and is
-- kept narrow, like provision_user:
--
--   * Only a platform administrator whose own account is not locked may
--     use it, and never on their own account.
--   * It finds exactly one account by email address, through the
--     users_account_lookup policy below, which applies to writ_owner only
--     and only to the address being looked up. It cannot list or search.
--   * It changes disabled_at and nothing else, acting as the account being
--     changed so that the trigger's security event is that user's.
--   * The event records who made the change and why.

CREATE POLICY users_account_lookup ON users
	FOR SELECT TO writ_owner
	USING (lower(email) = NULLIF(current_setting('app.account_lookup_email', true), ''));

-- The trigger now adds who changed the account and why, when
-- set_account_disabled changed it. Names are qualified because the
-- function may run with an empty search path.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION users_record_disabled_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	INSERT INTO public.security_events (user_id, event_type, metadata)
	VALUES (
		NEW.id,
		CASE WHEN NEW.disabled_at IS NULL THEN 'account.enabled' ELSE 'account.disabled' END,
		coalesce(NULLIF(current_setting('app.account_change', true), '')::jsonb, '{}'::jsonb)
	);
	RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION set_account_disabled(p_email text, p_disabled boolean, p_reason text)
RETURNS TABLE (user_id uuid, locked boolean)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	caller  uuid := public.current_user_id();
	address text := lower(btrim(coalesce(p_email, '')));
	matches uuid[];
	target  uuid;
	result  timestamptz;
BEGIN
	IF caller IS NULL OR NOT EXISTS (
		SELECT 1 FROM public.users u WHERE u.id = caller AND u.platform_admin AND u.disabled_at IS NULL
	) THEN
		RAISE EXCEPTION 'only a platform administrator may lock or unlock accounts'
			USING ERRCODE = 'insufficient_privilege';
	END IF;
	IF p_reason IS NULL OR length(btrim(p_reason)) = 0 OR length(p_reason) > 200 THEN
		RAISE EXCEPTION 'a reason of 1 to 200 characters is required' USING ERRCODE = 'check_violation';
	END IF;
	IF address = '' THEN
		RETURN;
	END IF;

	PERFORM set_config('app.account_lookup_email', address, true);
	SELECT array_agg(u.id) INTO matches FROM public.users u WHERE lower(u.email) = address;
	PERFORM set_config('app.account_lookup_email', '', true);

	IF matches IS NULL THEN
		RETURN;
	END IF;
	IF cardinality(matches) > 1 THEN
		RAISE EXCEPTION 'more than one account has that address' USING ERRCODE = 'cardinality_violation';
	END IF;
	target := matches[1];
	IF target = caller THEN
		RAISE EXCEPTION 'an administrator cannot lock or unlock their own account' USING ERRCODE = 'WRT01';
	END IF;

	PERFORM set_config('app.user_id', target::text, true);
	PERFORM set_config('app.account_change', jsonb_build_object('by', caller, 'reason', btrim(p_reason))::text, true);
	UPDATE public.users u
	SET disabled_at = CASE WHEN p_disabled THEN coalesce(u.disabled_at, now()) ELSE NULL END
	WHERE u.id = target
	RETURNING u.disabled_at INTO result;
	PERFORM set_config('app.account_change', '', true);
	PERFORM set_config('app.user_id', caller::text, true);

	RETURN QUERY SELECT target, result IS NOT NULL;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION set_account_disabled(text, boolean, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION set_account_disabled(text, boolean, text) TO writ_app;

-- +goose Down
DROP FUNCTION set_account_disabled(text, boolean, text);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION users_record_disabled_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	INSERT INTO security_events (user_id, event_type)
	VALUES (NEW.id, CASE WHEN NEW.disabled_at IS NULL THEN 'account.enabled' ELSE 'account.disabled' END);
	RETURN NULL;
END
$$;
-- +goose StatementEnd

DROP POLICY users_account_lookup ON users;
