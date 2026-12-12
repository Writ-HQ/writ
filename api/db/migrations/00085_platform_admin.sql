-- +goose Up

-- The admin panel's foundation (decision 0075). Platform administrators
-- (users.platform_admin, set only by an operator) see facts about
-- workspaces and accounts, never what is inside a workspace. Everything
-- here checks the caller in the database.

-- is_platform_admin says whether the caller is a platform administrator
-- whose account is not locked. SECURITY DEFINER so policies can use it
-- whatever rows the caller may see of users.
-- +goose StatementBegin
CREATE FUNCTION is_platform_admin() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT EXISTS (
		SELECT 1 FROM public.users u
		WHERE u.id = public.current_user_id() AND u.platform_admin AND u.disabled_at IS NULL
	)
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION is_platform_admin() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION is_platform_admin() TO writ_app;

-- platform_audit_log records what platform administrators do: who, what,
-- to which workspace or account, and why. Platform-scoped: neither a
-- tenant's nor a user's. Platform administrators read all of it and
-- write only as themselves; nobody changes or deletes a row, and the
-- retention purge never touches it. metadata names what changed, never
-- personal data; reason is the administrator's own words (a ticket
-- number, say).
CREATE TABLE platform_audit_log (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	actor_user_id uuid NOT NULL REFERENCES users (id),
	action        text NOT NULL CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),
	target_type   text NOT NULL CHECK (target_type IN ('tenant', 'user', 'mailing')),
	target_id     uuid NOT NULL,
	tenant_id     uuid REFERENCES tenants (id),
	reason        text CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 500),
	metadata      jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(metadata) = 'object'),
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE platform_audit_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform_audit_log FORCE ROW LEVEL SECURITY;

CREATE POLICY platform_audit_log_admin_select ON platform_audit_log
	FOR SELECT USING (is_platform_admin());
CREATE POLICY platform_audit_log_admin_insert ON platform_audit_log
	FOR INSERT WITH CHECK (actor_user_id = current_user_id() AND is_platform_admin());

GRANT SELECT, INSERT ON platform_audit_log TO writ_app;
REVOKE UPDATE, DELETE, TRUNCATE ON platform_audit_log FROM writ_app;

-- +goose StatementBegin
CREATE FUNCTION platform_audit_log_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'platform_audit_log is append-only'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER platform_audit_log_no_update_or_delete
	BEFORE UPDATE OR DELETE ON platform_audit_log
	FOR EACH ROW EXECUTE FUNCTION platform_audit_log_reject_change();

CREATE TRIGGER platform_audit_log_no_truncate
	BEFORE TRUNCATE ON platform_audit_log
	FOR EACH STATEMENT EXECUTE FUNCTION platform_audit_log_reject_change();

-- The functions below run as their owner, who is under row-level
-- security like everyone. Each turns app.platform_scan on for the length
-- of its one query, after checking the caller, and these policies let it
-- read across workspaces and accounts only then.
CREATE POLICY tenants_platform_scan ON tenants
	FOR SELECT TO writ_owner USING (current_setting('app.platform_scan', true) = 'on');
CREATE POLICY users_platform_scan ON users
	FOR SELECT TO writ_owner USING (current_setting('app.platform_scan', true) = 'on');

-- platform_workspace_counts counts live workspaces by kind and billing
-- status, with how many were created since p_since and how many trials
-- end before p_until. Counts only. Platform administrators only.
-- +goose StatementBegin
CREATE FUNCTION platform_workspace_counts(p_since timestamptz, p_until timestamptz)
RETURNS TABLE (kind text, billing_status text, workspaces bigint, created_since bigint, trials_ending bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may count workspaces' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT t.kind, t.billing_status, count(*),
		count(*) FILTER (WHERE t.created_at >= p_since),
		count(*) FILTER (WHERE t.billing_status = 'trial' AND t.trial_ends_at > now() AND t.trial_ends_at < p_until)
	FROM public.tenants t
	WHERE t.deleted_at IS NULL
	GROUP BY t.kind, t.billing_status
	ORDER BY t.kind, t.billing_status;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_workspace_counts(timestamptz, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_workspace_counts(timestamptz, timestamptz) TO writ_app;

-- platform_tenant_names names the given workspaces, for the admin panel's
-- activity list. Names and kinds only. Platform administrators only.
-- +goose StatementBegin
CREATE FUNCTION platform_tenant_names(p_ids uuid[])
RETURNS TABLE (id uuid, name text, kind text)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may name workspaces' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY SELECT t.id, t.name, t.kind FROM public.tenants t WHERE t.id = ANY (p_ids);
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_tenant_names(uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_tenant_names(uuid[]) TO writ_app;

-- platform_account_counts counts accounts: all of them, locked ones,
-- platform administrators, and those created since p_since. Counts only.
-- Platform administrators only.
-- +goose StatementBegin
CREATE FUNCTION platform_account_counts(p_since timestamptz)
RETURNS TABLE (accounts bigint, locked bigint, admins bigint, created_since bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may count accounts' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT count(*), count(*) FILTER (WHERE u.disabled_at IS NOT NULL),
		count(*) FILTER (WHERE u.platform_admin), count(*) FILTER (WHERE u.created_at >= p_since)
	FROM public.users u;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_account_counts(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_account_counts(timestamptz) TO writ_app;

-- platform_user_names names the given accounts, for the admin panel's
-- activity list: who acted and whom it was about. Platform
-- administrators only.
-- +goose StatementBegin
CREATE FUNCTION platform_user_names(p_ids uuid[])
RETURNS TABLE (id uuid, display_name text, email text)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may name accounts' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY SELECT u.id, u.display_name, coalesce(u.email, '') FROM public.users u WHERE u.id = ANY (p_ids);
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_user_names(uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_user_names(uuid[]) TO writ_app;

-- +goose Down
DROP POLICY users_platform_scan ON users;
DROP POLICY tenants_platform_scan ON tenants;
DROP FUNCTION platform_user_names(uuid[]);
DROP FUNCTION platform_account_counts(timestamptz);
DROP FUNCTION platform_tenant_names(uuid[]);
DROP FUNCTION platform_workspace_counts(timestamptz, timestamptz);
DROP TABLE platform_audit_log;
DROP FUNCTION platform_audit_log_reject_change();
DROP FUNCTION is_platform_admin();
