-- +goose Up

-- Invitations to Writ itself (decision 0105): a platform administrator
-- invites an address to create an account and one workspace while sign-up
-- is closed. An invitation to a team is in `invitations`; this one is to
-- no tenant. It ends when it makes a workspace, is revoked, or expires.
CREATE TABLE workspace_invitations (
	id                uuid PRIMARY KEY DEFAULT uuidv7(),
	email             text NOT NULL CHECK (length(email) BETWEEN 3 AND 320),
	language          text NOT NULL CHECK (language IN ('en', 'fr')),
	-- SHA-256 of the token in the emailed link, which is made by the job
	-- that sends it. Until then, of a token nobody has.
	token_hash        bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
	invited_by        uuid NOT NULL REFERENCES users (id),
	expires_at        timestamptz NOT NULL,
	email_tried_at    timestamptz,
	emailed_at        timestamptz,
	email_rejected_at timestamptz,
	revoked_at        timestamptz,
	used_at           timestamptz,
	used_by           uuid REFERENCES users (id),
	tenant_id         uuid REFERENCES tenants (id),
	created_at        timestamptz NOT NULL DEFAULT now(),
	updated_at        timestamptz NOT NULL DEFAULT now(),
	CHECK ((used_at IS NULL) = (used_by IS NULL)),
	CHECK ((used_at IS NULL) = (tenant_id IS NULL)),
	CHECK (used_at IS NULL OR revoked_at IS NULL)
);

-- One open invitation per address: inviting again replaces it.
CREATE UNIQUE INDEX workspace_invitations_open_key ON workspace_invitations (lower(email))
	WHERE revoked_at IS NULL AND used_at IS NULL;

-- +goose StatementBegin
CREATE FUNCTION current_workspace_invitation_id() RETURNS uuid
LANGUAGE sql STABLE PARALLEL SAFE AS $$
	SELECT NULLIF(current_setting('app.workspace_invitation_id', true), '')::uuid
$$;
-- +goose StatementEnd

ALTER TABLE workspace_invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_invitations FORCE ROW LEVEL SECURITY;

-- Platform administrators see and change all of them.
CREATE POLICY workspace_invitations_admin_select ON workspace_invitations
	FOR SELECT USING (is_platform_admin());
CREATE POLICY workspace_invitations_admin_insert ON workspace_invitations
	FOR INSERT WITH CHECK (is_platform_admin() AND invited_by = current_user_id());
CREATE POLICY workspace_invitations_admin_update ON workspace_invitations
	FOR UPDATE USING (is_platform_admin()) WITH CHECK (is_platform_admin());

-- The job that emails one names its id.
CREATE POLICY workspace_invitations_named_select ON workspace_invitations
	FOR SELECT USING (id = current_workspace_invitation_id());
CREATE POLICY workspace_invitations_named_update ON workspace_invitations
	FOR UPDATE USING (id = current_workspace_invitation_id())
	WITH CHECK (id = current_workspace_invitation_id() AND used_at IS NULL);

GRANT SELECT, INSERT, UPDATE ON workspace_invitations TO writ_app;
REVOKE DELETE, TRUNCATE ON workspace_invitations FROM writ_app;

-- The daily purge removes those that ended a while ago: they hold an
-- address.
CREATE POLICY workspace_invitations_purge_select ON workspace_invitations
	FOR SELECT TO writ_owner USING (purging());
CREATE POLICY workspace_invitations_purge_delete ON workspace_invitations
	FOR DELETE TO writ_owner USING (purging());

-- The functions below run as writ_owner, which is under row-level
-- security too: they see invitations only while they say so.
CREATE POLICY workspace_invitations_lookup_select ON workspace_invitations
	FOR SELECT TO writ_owner USING (current_setting('app.workspace_invitation_lookup', true) = 'on');
CREATE POLICY workspace_invitations_lookup_update ON workspace_invitations
	FOR UPDATE TO writ_owner USING (current_setting('app.workspace_invitation_lookup', true) = 'on');

-- workspace_invitation_is_to says whether a token is of an open invitation
-- to this address, for someone who has no account yet. It does not say why
-- not.
-- +goose StatementBegin
CREATE FUNCTION workspace_invitation_is_to(p_token_hash bytea, p_email text) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_found boolean;
BEGIN
	PERFORM set_config('app.workspace_invitation_lookup', 'on', true);
	SELECT EXISTS (
		SELECT 1 FROM public.workspace_invitations i
		WHERE i.token_hash = p_token_hash AND lower(i.email) = lower(p_email)
		  AND i.used_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()
	) INTO v_found;
	PERFORM set_config('app.workspace_invitation_lookup', '', true);
	RETURN v_found;
END
$$;
-- +goose StatementEnd

-- has_workspace_invitation says whether the caller's own verified address
-- has an open invitation (users.email holds only verified addresses).
-- +goose StatementBegin
CREATE FUNCTION has_workspace_invitation() RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_found boolean;
BEGIN
	PERFORM set_config('app.workspace_invitation_lookup', 'on', true);
	SELECT EXISTS (
		SELECT 1 FROM public.workspace_invitations i
		JOIN public.users u ON lower(u.email) = lower(i.email)
		WHERE u.id = public.current_user_id()
		  AND i.used_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()
	) INTO v_found;
	PERFORM set_config('app.workspace_invitation_lookup', '', true);
	RETURN v_found;
END
$$;
-- +goose StatementEnd

-- use_workspace_invitation spends the caller's open invitation on the
-- workspace they are creating, in that transaction. False without one. Two
-- at once wait for each other, and the second finds none.
-- +goose StatementBegin
CREATE FUNCTION use_workspace_invitation() RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_used integer;
BEGIN
	IF public.current_tenant_id() IS NULL THEN
		RETURN false;
	END IF;
	PERFORM set_config('app.workspace_invitation_lookup', 'on', true);
	UPDATE public.workspace_invitations i
	SET used_at = now(), used_by = u.id, tenant_id = public.current_tenant_id(), updated_at = now()
	FROM public.users u
	WHERE u.id = public.current_user_id() AND lower(u.email) = lower(i.email)
	  AND i.used_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now();
	GET DIAGNOSTICS v_used = ROW_COUNT;
	PERFORM set_config('app.workspace_invitation_lookup', '', true);
	RETURN v_used > 0;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION workspace_invitation_is_to(bytea, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION has_workspace_invitation() FROM PUBLIC;
REVOKE ALL ON FUNCTION use_workspace_invitation() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION workspace_invitation_is_to(bytea, text) TO writ_app;
GRANT EXECUTE ON FUNCTION has_workspace_invitation() TO writ_app;
GRANT EXECUTE ON FUNCTION use_workspace_invitation() TO writ_app;

ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_target_type_check;
ALTER TABLE platform_audit_log ADD CONSTRAINT platform_audit_log_target_type_check
	CHECK (target_type IN ('tenant', 'user', 'mailing', 'job', 'error', 'invitation'));

-- +goose Down
ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_target_type_check;
ALTER TABLE platform_audit_log ADD CONSTRAINT platform_audit_log_target_type_check
	CHECK (target_type IN ('tenant', 'user', 'mailing', 'job', 'error'));
DROP FUNCTION use_workspace_invitation();
DROP FUNCTION has_workspace_invitation();
DROP FUNCTION workspace_invitation_is_to(bytea, text);
DROP TABLE workspace_invitations;
DROP FUNCTION current_workspace_invitation_id();
