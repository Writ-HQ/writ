-- +goose Up

-- The weekly briefing (decision 0097). Once an hour the worker asks which
-- workspaces have it on, with their time zone, before it knows any
-- workspace: this function says only that, for live workspaces.
CREATE POLICY assist_settings_scan ON assist_settings
	FOR SELECT TO writ_owner
	USING (current_setting('app.assist_scan', true) = 'on');
CREATE POLICY tenants_assist_scan ON tenants
	FOR SELECT TO writ_owner
	USING (current_setting('app.assist_scan', true) = 'on');

-- +goose StatementBegin
CREATE FUNCTION assistants_on(p_assistant text)
RETURNS TABLE (tenant_id uuid, time_zone text)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	PERFORM set_config('app.assist_scan', 'on', true);
	RETURN QUERY
		SELECT s.tenant_id, t.time_zone FROM public.assist_settings s
		JOIN public.tenants t ON t.id = s.tenant_id
		WHERE s.assistant = p_assistant AND s.enabled AND t.deleted_at IS NULL
		ORDER BY s.tenant_id;
	PERFORM set_config('app.assist_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION assistants_on(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION assistants_on(text) TO writ_app;

-- An approved briefing is emailed to the workspace's owners, once each.
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach', 'suspension', 'mailbox', 'sending_domain', 'briefing'));

-- +goose Down

DELETE FROM automatic_sends WHERE kind = 'briefing';
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach', 'suspension', 'mailbox', 'sending_domain'));
DROP FUNCTION assistants_on(text);
DROP POLICY tenants_assist_scan ON tenants;
DROP POLICY assist_settings_scan ON assist_settings;
