-- +goose Up

-- Someone invited to a team may create an account while sign-up is closed
-- (decision 0069). They have no account yet, so neither policy on
-- invitations shows them theirs: this function finds the one invitation a
-- token names, across tenants, as find_petition does (migration 00076).
-- It returns ids; whether the invitation is good is asked in its tenant.
CREATE POLICY invitations_token_lookup ON invitations
	FOR SELECT TO writ_owner
	USING (token_hash = decode(NULLIF(current_setting('app.invitation_token_hash', true), ''), 'hex'));

-- +goose StatementBegin
CREATE FUNCTION find_invitation(p_token_hash bytea)
RETURNS TABLE (tenant_id uuid, invitation_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_token_hash IS NULL OR length(p_token_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.invitation_token_hash', encode(p_token_hash, 'hex'), true);
	RETURN QUERY
		SELECT i.tenant_id, i.id FROM public.invitations i
		WHERE i.token_hash = p_token_hash
		  AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now();
	PERFORM set_config('app.invitation_token_hash', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_invitation(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_invitation(bytea) TO writ_app;

-- +goose Down
DROP FUNCTION find_invitation(bytea);
DROP POLICY invitations_token_lookup ON invitations;
