-- +goose Up

-- The admin panel, phase 3: accounts (decision 0078). Platform
-- administrators list and open accounts (who, their workspaces and roles,
-- the types and times of their security events), lock and unlock one, see
-- what Writ holds about an account for an access request, and close one.
-- None of it shows what is inside a workspace.

-- users.closed_at: the account was closed at a platform administrator's
-- hands. Its name, address and face are gone; the row stays so that what
-- it did in workspaces still reads. Only close_account sets it.
ALTER TABLE users ADD COLUMN closed_at timestamptz;

-- +goose StatementBegin
CREATE FUNCTION users_reject_closed_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF current_user = 'writ_app' AND NEW.closed_at IS DISTINCT FROM OLD.closed_at THEN
		RAISE EXCEPTION 'an account is closed only through close_account' USING ERRCODE = 'insufficient_privilege';
	END IF;
	RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER users_closed_is_guarded
	BEFORE UPDATE ON users
	FOR EACH ROW
	EXECUTE FUNCTION users_reject_closed_change();

ALTER TABLE security_events DROP CONSTRAINT security_events_event_type_check;
ALTER TABLE security_events ADD CONSTRAINT security_events_event_type_check
	CHECK (event_type IN (
		'user.provisioned',
		'profile.email_changed',
		'auth.mfa_required',
		'account.disabled',
		'account.enabled',
		'platform_admin.granted',
		'platform_admin.revoked',
		'sign_in_method.added',
		'sign_in_method.removed',
		'password.reset',
		'account.closed'
	));

-- While a panel function scans, its owner reads every membership and the
-- tenants they belong to (tenants_platform_scan and
-- memberships_platform_scan, migrations 00088 and 00089).

-- platform_accounts lists accounts, newest first, for platform
-- administrators: name, address, language, whether a platform admin,
-- locked or closed, and how many workspaces they are an active member of.
-- p_query matches the name or address; p_status is active, locked or
-- closed (locked means locked and not closed). After p_after (an id).
-- +goose StatementBegin
CREATE FUNCTION platform_accounts(p_query text, p_status text, p_admin boolean, p_no_workspace boolean, p_after uuid, p_limit integer)
RETURNS TABLE (
	id uuid, display_name text, email text, locale text, platform_admin boolean, disabled_at timestamptz,
	closed_at timestamptz, created_at timestamptz, workspaces bigint
)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	pattern text := '%' || replace(replace(replace(lower(btrim(coalesce(p_query, ''))), '\', '\\'), '%', '\%'), '_', '\_') || '%';
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may list accounts' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT a.id, a.display_name, a.email, a.locale, a.platform_admin, a.disabled_at, a.closed_at, a.created_at, a.workspaces
	FROM (
		SELECT u.id, u.display_name, coalesce(u.email, '') AS email, u.locale, u.platform_admin, u.disabled_at,
			u.closed_at, u.created_at,
			(SELECT count(*) FROM public.memberships m JOIN public.tenants t ON t.id = m.tenant_id
			 WHERE m.user_id = u.id AND m.status = 'active' AND m.deleted_at IS NULL AND t.deleted_at IS NULL) AS workspaces
		FROM public.users u
		WHERE (lower(u.display_name) LIKE pattern OR lower(coalesce(u.email, '')) LIKE pattern)
			AND (p_admin IS NULL OR u.platform_admin = p_admin)
			AND (p_after IS NULL OR u.id < p_after)
			AND (p_status IS NULL
				OR (p_status = 'active' AND u.disabled_at IS NULL AND u.closed_at IS NULL)
				OR (p_status = 'locked' AND u.disabled_at IS NOT NULL AND u.closed_at IS NULL)
				OR (p_status = 'closed' AND u.closed_at IS NOT NULL))
	) a
	WHERE p_no_workspace IS NULL OR (a.workspaces = 0) = p_no_workspace
	ORDER BY a.id DESC
	LIMIT p_limit;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_accounts(text, text, boolean, boolean, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_accounts(text, text, boolean, boolean, uuid, integer) TO writ_app;

-- platform_account_workspaces lists the live workspaces an account is on
-- (active, suspended or invited), with its role, and whether it is the
-- only active owner there: closing the account waits for another owner.
-- +goose StatementBegin
CREATE FUNCTION platform_account_workspaces(p_user uuid)
RETURNS TABLE (tenant_id uuid, name text, kind text, member_id uuid, role text, status text, sole_owner boolean, joined_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may open an account' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT t.id, t.name, t.kind, m.id, m.role, m.status,
		m.role = 'owner' AND m.status = 'active' AND NOT EXISTS (
			SELECT 1 FROM public.memberships o
			WHERE o.tenant_id = t.id AND o.id <> m.id AND o.role = 'owner' AND o.status = 'active' AND o.deleted_at IS NULL),
		m.created_at
	FROM public.memberships m JOIN public.tenants t ON t.id = m.tenant_id
	WHERE m.user_id = p_user AND m.deleted_at IS NULL AND t.deleted_at IS NULL
	ORDER BY m.created_at;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_account_workspaces(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_account_workspaces(uuid) TO writ_app;

-- platform_account reads one account for platform administrators, with
-- its subject at the identity provider, which closing it needs and the
-- panel never shows.
-- +goose StatementBegin
CREATE FUNCTION platform_account(p_user uuid)
RETURNS TABLE (
	id uuid, display_name text, email text, locale text, platform_admin boolean, disabled_at timestamptz,
	closed_at timestamptz, created_at timestamptz, external_auth_id text
)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may open an account' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT u.id, u.display_name, coalesce(u.email, ''), u.locale, u.platform_admin, u.disabled_at, u.closed_at,
		u.created_at, u.external_auth_id
	FROM public.users u WHERE u.id = p_user;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_account(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_account(uuid) TO writ_app;

-- platform_account_events returns an account's security events, newest
-- first, at most p_limit. The panel shows their types and times; the
-- access report also their details, which never hold a secret.
-- +goose StatementBegin
CREATE FUNCTION platform_account_events(p_user uuid, p_limit integer)
RETURNS TABLE (id uuid, event_type text, metadata jsonb, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	was text := current_setting('app.user_id', true);
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may read an account''s events' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.user_id', p_user::text, true);
	RETURN QUERY
	SELECT e.id, e.event_type, e.metadata, e.created_at
	FROM public.security_events e WHERE e.user_id = p_user
	ORDER BY e.created_at DESC, e.id DESC
	LIMIT p_limit;
	PERFORM set_config('app.user_id', coalesce(was, ''), true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_account_events(uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_account_events(uuid, integer) TO writ_app;

-- platform_account_terms and platform_account_creations are the rest of
-- what an access report about an account holds: the terms it agreed to
-- and the workspaces it created.
-- +goose StatementBegin
CREATE FUNCTION platform_account_terms(p_user uuid)
RETURNS TABLE (version text, accepted_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	was text := current_setting('app.user_id', true);
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may read an account''s terms' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.user_id', p_user::text, true);
	RETURN QUERY
	SELECT a.version, a.accepted_at FROM public.terms_acceptances a WHERE a.user_id = p_user ORDER BY a.accepted_at;
	PERFORM set_config('app.user_id', coalesce(was, ''), true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_account_terms(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_account_terms(uuid) TO writ_app;

-- +goose StatementBegin
CREATE FUNCTION platform_account_creations(p_user uuid)
RETURNS TABLE (tenant_id uuid, name text, kind text, trial boolean, created_at timestamptz)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	was text := current_setting('app.user_id', true);
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may read an account''s workspaces' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.user_id', p_user::text, true);
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT c.tenant_id, t.name, t.kind, c.trial, c.created_at
	FROM public.workspace_creations c JOIN public.tenants t ON t.id = c.tenant_id
	WHERE c.user_id = p_user ORDER BY c.created_at;
	PERFORM set_config('app.platform_scan', '', true);
	PERFORM set_config('app.user_id', coalesce(was, ''), true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_account_creations(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_account_creations(uuid) TO writ_app;

-- set_account_locked locks or unlocks an account by id, as
-- set_account_disabled does by address (migration 00022): only for a
-- platform administrator whose account is not locked, never on their own
-- account (WRT01) or a closed one. The users trigger records the security event,
-- with who and why. It returns whether the account was found and whether
-- anything changed.
-- +goose StatementBegin
CREATE FUNCTION set_account_locked(p_user uuid, p_locked boolean, p_reason text)
RETURNS TABLE (found boolean, changed boolean)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	caller uuid := public.current_user_id();
	was    text := current_setting('app.user_id', true);
	cur    timestamptz;
	shut   timestamptz;
	hit    boolean;
	moved  boolean := false;
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may lock or unlock accounts' USING ERRCODE = 'insufficient_privilege';
	END IF;
	IF p_reason IS NULL OR length(btrim(p_reason)) = 0 OR length(p_reason) > 200 THEN
		RAISE EXCEPTION 'a reason of 1 to 200 characters is required' USING ERRCODE = 'check_violation';
	END IF;
	IF p_user = caller THEN
		RAISE EXCEPTION 'an administrator cannot lock or unlock their own account' USING ERRCODE = 'WRT01';
	END IF;
	-- As the account itself, so that the trigger's event is its own.
	PERFORM set_config('app.user_id', p_user::text, true);
	SELECT u.disabled_at, u.closed_at INTO cur, shut FROM public.users u WHERE u.id = p_user FOR UPDATE;
	hit := FOUND;
	IF hit AND shut IS NULL AND (cur IS NULL) = p_locked THEN
		PERFORM set_config('app.account_change', jsonb_build_object('by', caller, 'reason', p_reason)::text, true);
		UPDATE public.users u SET disabled_at = CASE WHEN p_locked THEN now() ELSE NULL END WHERE u.id = p_user;
		PERFORM set_config('app.account_change', '', true);
		moved := true;
	END IF;
	PERFORM set_config('app.user_id', coalesce(was, ''), true);
	RETURN QUERY SELECT hit, moved;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION set_account_locked(uuid, boolean, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION set_account_locked(uuid, boolean, text) TO writ_app;

-- close_account closes an account once it is on no live workspace: it
-- locks it, blanks its name, address and face, sets closed_at and records
-- account.closed. Only for a platform administrator, never on their own
-- account or another administrator's. It returns 'closed', 'not_found',
-- 'already_closed', 'platform_admin' (take the rights away first) or
-- 'on_a_workspace' (take them off every workspace first).
-- +goose StatementBegin
CREATE FUNCTION close_account(p_user uuid, p_reason text)
RETURNS text
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	caller uuid := public.current_user_id();
	was    text := current_setting('app.user_id', true);
	admin  boolean;
	shut   timestamptz;
	result text;
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may close accounts' USING ERRCODE = 'insufficient_privilege';
	END IF;
	IF p_reason IS NULL OR length(btrim(p_reason)) = 0 OR length(p_reason) > 500 THEN
		RAISE EXCEPTION 'a reason of 1 to 500 characters is required' USING ERRCODE = 'check_violation';
	END IF;
	IF p_user = caller THEN
		RAISE EXCEPTION 'an administrator cannot close their own account' USING ERRCODE = 'WRT01';
	END IF;
	PERFORM set_config('app.user_id', p_user::text, true);
	SELECT u.platform_admin, u.closed_at INTO admin, shut FROM public.users u WHERE u.id = p_user FOR UPDATE;
	IF NOT FOUND THEN
		result := 'not_found';
	ELSIF shut IS NOT NULL THEN
		result := 'already_closed';
	ELSIF admin THEN
		result := 'platform_admin';
	ELSE
		PERFORM set_config('app.platform_scan', 'on', true);
		IF EXISTS (
			SELECT 1 FROM public.memberships m JOIN public.tenants t ON t.id = m.tenant_id
			WHERE m.user_id = p_user AND m.deleted_at IS NULL AND t.deleted_at IS NULL
		) THEN
			result := 'on_a_workspace';
		END IF;
		PERFORM set_config('app.platform_scan', '', true);
	END IF;
	IF result IS NULL THEN
		PERFORM set_config('app.account_change', jsonb_build_object('by', caller, 'reason', p_reason)::text, true);
		UPDATE public.users u
		SET closed_at = now(), disabled_at = coalesce(u.disabled_at, now()),
			email = NULL, display_name = '', avatar = NULL
		WHERE u.id = p_user;
		PERFORM set_config('app.account_change', '', true);
		INSERT INTO public.security_events (user_id, event_type, metadata)
		VALUES (p_user, 'account.closed', jsonb_build_object('by', caller, 'reason', p_reason));
		result := 'closed';
	END IF;
	PERFORM set_config('app.user_id', coalesce(was, ''), true);
	RETURN result;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION close_account(uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION close_account(uuid, text) TO writ_app;

-- +goose Down
REVOKE ALL ON FUNCTION close_account(uuid, text) FROM writ_app;
DROP FUNCTION close_account(uuid, text);
DROP FUNCTION set_account_locked(uuid, boolean, text);
DROP FUNCTION platform_account_creations(uuid);
DROP FUNCTION platform_account_terms(uuid);
DROP FUNCTION platform_account_events(uuid, integer);
DROP FUNCTION platform_account(uuid);
DROP FUNCTION platform_account_workspaces(uuid);
DROP FUNCTION platform_accounts(text, text, boolean, boolean, uuid, integer);
-- Fails while account.closed events exist; they are append-only.
ALTER TABLE security_events DROP CONSTRAINT security_events_event_type_check;
ALTER TABLE security_events ADD CONSTRAINT security_events_event_type_check
	CHECK (event_type IN (
		'user.provisioned',
		'profile.email_changed',
		'auth.mfa_required',
		'account.disabled',
		'account.enabled',
		'platform_admin.granted',
		'platform_admin.revoked',
		'sign_in_method.added',
		'sign_in_method.removed',
		'password.reset'
	));
DROP TRIGGER users_closed_is_guarded ON users;
DROP FUNCTION users_reject_closed_change();
ALTER TABLE users DROP COLUMN closed_at;
