-- +goose Up

-- The admin panel, phase 2: workspaces (decision 0076). Platform
-- administrators list and open workspaces (facts and counts only, never
-- what is inside) and suspend one for abuse. A suspended workspace is
-- read-only, as one whose trial has ended is, and Writ sends nothing for
-- it; its team can still read and export.

ALTER TABLE tenants ADD COLUMN suspended_at timestamptz;

-- The API role may not suspend a workspace or lift a suspension: only
-- set_tenant_suspended, below, as writ_owner, for a platform
-- administrator.
-- +goose StatementBegin
CREATE FUNCTION tenants_reject_suspension_change() RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF current_user = 'writ_app' AND NEW.suspended_at IS DISTINCT FROM OLD.suspended_at THEN
		RAISE EXCEPTION 'a tenant is suspended only through set_tenant_suspended' USING ERRCODE = 'insufficient_privilege';
	END IF;
	RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER tenants_suspension_is_guarded
	BEFORE UPDATE ON tenants
	FOR EACH ROW
	EXECUTE FUNCTION tenants_reject_suspension_change();

-- set_tenant_suspended suspends a live workspace (p_suspended) or lifts
-- its suspension, for a platform administrator whose account is not
-- locked. It records the change in the workspace's audit log, which its
-- owners read, without the reason (that stays in platform_audit_log,
-- written by the caller). It returns whether the workspace was found and
-- whether anything changed.
-- +goose StatementBegin
CREATE FUNCTION set_tenant_suspended(p_tenant uuid, p_suspended boolean)
RETURNS TABLE (found boolean, changed boolean)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	caller uuid := public.current_user_id();
	was    text := current_setting('app.tenant_id', true);
	now_at timestamptz;
	hit    boolean;
	moved  boolean := false;
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may suspend a workspace' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.tenant_id', p_tenant::text, true);
	SELECT t.suspended_at INTO now_at FROM public.tenants t WHERE t.id = p_tenant AND t.deleted_at IS NULL FOR UPDATE;
	hit := FOUND;
	IF hit AND (now_at IS NULL) = p_suspended THEN
		UPDATE public.tenants t
		SET suspended_at = CASE WHEN p_suspended THEN now() ELSE NULL END
		WHERE t.id = p_tenant;
		IF p_suspended THEN
			INSERT INTO public.audit_log (tenant_id, actor_user_id, action, entity_type, entity_id, metadata)
			VALUES (p_tenant, caller, 'tenant.suspended', 'tenant', p_tenant, '{}'::jsonb);
		ELSE
			INSERT INTO public.audit_log (tenant_id, actor_user_id, action, entity_type, entity_id, metadata)
			VALUES (p_tenant, caller, 'tenant.unsuspended', 'tenant', p_tenant, '{}'::jsonb);
		END IF;
		moved := true;
	END IF;
	PERFORM set_config('app.tenant_id', coalesce(was, ''), true);
	RETURN QUERY SELECT hit, moved;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION set_tenant_suspended(uuid, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION set_tenant_suspended(uuid, boolean) TO writ_app;

-- The list counts each workspace's active members across workspaces, so
-- the function's owner may read memberships while it scans, as with
-- tenants and users (migration 00085).
CREATE POLICY memberships_platform_scan ON memberships
	FOR SELECT TO writ_owner USING (current_setting('app.platform_scan', true) = 'on');

-- platform_workspaces lists live workspaces, newest first, for platform
-- administrators: name, slug, kind, billing, suspension and how many
-- active members. p_query matches the name or slug; the other filters
-- are exact. After p_after (an id) when given. Never what is inside one.
-- +goose StatementBegin
CREATE FUNCTION platform_workspaces(p_query text, p_kind text, p_billing text, p_suspended boolean, p_after uuid, p_limit integer)
RETURNS TABLE (
	id uuid, name text, slug text, kind text, billing_status text, trial_ends_at timestamptz,
	grace_ends_at timestamptz, suspended_at timestamptz, created_at timestamptz, members bigint
)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	pattern text := '%' || replace(replace(replace(lower(btrim(coalesce(p_query, ''))), '\', '\\'), '%', '\%'), '_', '\_') || '%';
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may list workspaces' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT t.id, t.name, t.slug, t.kind, t.billing_status, t.trial_ends_at, t.grace_ends_at, t.suspended_at, t.created_at,
		(SELECT count(*) FROM public.memberships m WHERE m.tenant_id = t.id AND m.status = 'active')
	FROM public.tenants t
	WHERE t.deleted_at IS NULL
		AND (lower(t.name) LIKE pattern OR lower(t.slug) LIKE pattern)
		AND (p_kind IS NULL OR t.kind = p_kind)
		AND (p_billing IS NULL OR t.billing_status = p_billing)
		AND (p_suspended IS NULL OR (t.suspended_at IS NOT NULL) = p_suspended)
		AND (p_after IS NULL OR t.id < p_after)
	ORDER BY t.id DESC
	LIMIT p_limit;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_workspaces(text, text, text, boolean, uuid, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_workspaces(text, text, text, boolean, uuid, integer) TO writ_app;

-- platform_workspace is one live workspace for platform administrators:
-- the facts the list has, its time zone, its active members by role and
-- who its owners are (ids, named through platform_user_names). Nothing
-- inside it.
-- +goose StatementBegin
CREATE FUNCTION platform_workspace(p_tenant uuid)
RETURNS TABLE (
	id uuid, name text, slug text, kind text, time_zone text, billing_status text, trial_ends_at timestamptz,
	grace_ends_at timestamptz, suspended_at timestamptz, created_at timestamptz,
	owners bigint, admins bigint, staff bigint, volunteers bigint, owner_ids uuid[]
)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	was text := current_setting('app.tenant_id', true);
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may open a workspace' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.tenant_id', p_tenant::text, true);
	RETURN QUERY
	SELECT t.id, t.name, t.slug, t.kind, t.time_zone, t.billing_status, t.trial_ends_at, t.grace_ends_at,
		t.suspended_at, t.created_at,
		count(m.id) FILTER (WHERE m.role = 'owner'), count(m.id) FILTER (WHERE m.role = 'admin'),
		count(m.id) FILTER (WHERE m.role = 'staff'), count(m.id) FILTER (WHERE m.role = 'volunteer'),
		coalesce(array_agg(m.user_id ORDER BY m.created_at) FILTER (WHERE m.role = 'owner'), '{}')
	FROM public.tenants t
	LEFT JOIN public.memberships m ON m.tenant_id = t.id AND m.status = 'active'
	WHERE t.id = p_tenant AND t.deleted_at IS NULL
	GROUP BY t.id;
	PERFORM set_config('app.tenant_id', coalesce(was, ''), true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_workspace(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_workspace(uuid) TO writ_app;

-- platform_people_count counts a workspace's live people, for platform
-- administrators. A count only.
-- +goose StatementBegin
CREATE FUNCTION platform_people_count(p_tenant uuid) RETURNS bigint
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	was text := current_setting('app.tenant_id', true);
	n   bigint;
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may count a workspace''s people' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.tenant_id', p_tenant::text, true);
	SELECT count(*) INTO n FROM public.people p WHERE p.tenant_id = p_tenant AND p.deleted_at IS NULL;
	PERFORM set_config('app.tenant_id', coalesce(was, ''), true);
	RETURN n;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_people_count(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_people_count(uuid) TO writ_app;

-- platform_mailings_sent counts a workspace's mailings sent since
-- p_since, and the emails they went to, for platform administrators.
-- Counts only.
-- +goose StatementBegin
CREATE FUNCTION platform_mailings_sent(p_tenant uuid, p_since timestamptz)
RETURNS TABLE (mailings bigint, recipients bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	was text := current_setting('app.tenant_id', true);
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may count a workspace''s mailings' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.tenant_id', p_tenant::text, true);
	RETURN QUERY
	SELECT count(*), coalesce(sum(m.recipient_count), 0)::bigint
	FROM public.mailings m
	WHERE m.tenant_id = p_tenant AND m.started_at >= p_since AND m.deleted_at IS NULL;
	PERFORM set_config('app.tenant_id', coalesce(was, ''), true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_mailings_sent(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_mailings_sent(uuid, timestamptz) TO writ_app;

-- Writ's email telling a workspace's owners it was suspended, or that the
-- suspension was lifted, is an automatic send of kind suspension, at most
-- once per owner and change.
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach', 'suspension'));

-- +goose Down
DELETE FROM automatic_sends WHERE kind = 'suspension';
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach'));
DROP FUNCTION platform_mailings_sent(uuid, timestamptz);
DROP FUNCTION platform_people_count(uuid);
DROP FUNCTION platform_workspace(uuid);
DROP FUNCTION platform_workspaces(text, text, text, boolean, uuid, integer);
DROP POLICY memberships_platform_scan ON memberships;
DROP FUNCTION set_tenant_suspended(uuid, boolean);
DROP TRIGGER tenants_suspension_is_guarded ON tenants;
DROP FUNCTION tenants_reject_suspension_change();
ALTER TABLE tenants DROP COLUMN suspended_at;
