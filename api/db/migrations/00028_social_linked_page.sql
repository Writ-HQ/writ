-- +goose Up

-- Meta's webhook brings an Instagram account's messages through the
-- Facebook Page it is linked to: Writ subscribes the Page on connecting
-- (docs/decisions/0029). So that disconnecting a Page does not silence an
-- Instagram account still connected, an Instagram account records its
-- Page, and the Page is unsubscribed only when neither it nor an account
-- linked to it is connected, in any tenant.
ALTER TABLE social_accounts
	ADD COLUMN linked_page_id text CHECK (linked_page_id ~ '^[0-9]{1,30}$'),
	ADD CONSTRAINT social_accounts_linked_page_only_for_instagram
		CHECK (platform = 'instagram' OR linked_page_id IS NULL);

-- As with find_social_account (migration 00026): a policy that applies to
-- writ_owner only and only to the Page being asked about, read through a
-- narrow function that answers yes or no.
CREATE POLICY social_accounts_page_lookup ON social_accounts
	FOR SELECT TO writ_owner
	USING ((platform = 'facebook' AND external_id = NULLIF(current_setting('app.social_page_id', true), ''))
		OR linked_page_id = NULLIF(current_setting('app.social_page_id', true), ''));

-- +goose StatementBegin
CREATE FUNCTION social_page_in_use(p_page_id text)
RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	in_use boolean;
BEGIN
	IF p_page_id IS NULL OR p_page_id !~ '^[0-9]{1,30}$' THEN
		RETURN false;
	END IF;
	PERFORM set_config('app.social_page_id', p_page_id, true);
	SELECT EXISTS (
		SELECT 1 FROM public.social_accounts a
		WHERE a.status = 'connected'
			AND ((a.platform = 'facebook' AND a.external_id = p_page_id) OR a.linked_page_id = p_page_id)
	) INTO in_use;
	PERFORM set_config('app.social_page_id', '', true);
	RETURN in_use;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION social_page_in_use(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION social_page_in_use(text) TO writ_app;

-- +goose Down
DROP FUNCTION social_page_in_use(text);
DROP POLICY social_accounts_page_lookup ON social_accounts;
ALTER TABLE social_accounts
	DROP CONSTRAINT social_accounts_linked_page_only_for_instagram,
	DROP COLUMN linked_page_id;
