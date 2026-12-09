-- +goose Up

-- Importing a Facebook Page's existing Messenger conversations when it is
-- connected (docs/decisions/0039). Owned by the social module.
--
-- history_import is where the import is: pending (a job is queued or
-- running), done, failed (it can be tried again by connecting the Page
-- again) or skipped (another workspace had the Page before, so its
-- history is not this one's). Null: never asked for, as for Instagram
-- accounts and Pages connected before this change.
ALTER TABLE social_accounts
	ADD COLUMN history_import text CHECK (history_import IN ('pending', 'done', 'failed', 'skipped')),
	ADD COLUMN history_imported_at timestamptz,
	ADD COLUMN history_conversations integer NOT NULL DEFAULT 0 CHECK (history_conversations >= 0),
	ADD COLUMN history_messages integer NOT NULL DEFAULT 0 CHECK (history_messages >= 0),
	ADD CONSTRAINT social_accounts_history_facebook_only
		CHECK (history_import IS NULL OR platform = 'facebook'),
	ADD CONSTRAINT social_accounts_history_imported_when_done
		CHECK ((history_import = 'done') = (history_imported_at IS NOT NULL));

-- A conversation whose history the import has brought in: an import tried
-- again (River retries it) passes over it without asking Meta again.
ALTER TABLE social_threads ADD COLUMN history_imported_at timestamptz;

-- Whether another tenant has ever had this account (connected or not:
-- accounts are never deleted). The history of a Page that was another
-- workspace's is not imported: what was written to it then belongs to that
-- workspace (decision 0024), and an office's never goes to a campaign
-- (decision 0008). Read through the social_accounts_webhook_lookup policy
-- (migration 00026), which shows writ_owner only the account being looked
-- up; it answers yes or no. The tenant asking is the transaction's own
-- (app.tenant_id), never an argument, so no caller can ask on another
-- tenant's behalf; without one it answers yes, and nothing is imported.
-- +goose StatementBegin
CREATE FUNCTION social_account_held_elsewhere(p_platform text, p_external_id text)
RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	elsewhere boolean;
	asking uuid := NULLIF(current_setting('app.tenant_id', true), '')::uuid;
BEGIN
	IF p_platform IS NULL OR p_platform NOT IN ('facebook', 'instagram')
		OR p_external_id IS NULL OR p_external_id !~ '^[0-9]{1,30}$' OR asking IS NULL THEN
		RETURN true;
	END IF;
	PERFORM set_config('app.social_platform', p_platform, true);
	PERFORM set_config('app.social_external_id', p_external_id, true);
	SELECT EXISTS (
		SELECT 1 FROM public.social_accounts a
		WHERE a.platform = p_platform AND a.external_id = p_external_id AND a.tenant_id <> asking
	) INTO elsewhere;
	PERFORM set_config('app.social_platform', '', true);
	PERFORM set_config('app.social_external_id', '', true);
	RETURN elsewhere;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION social_account_held_elsewhere(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION social_account_held_elsewhere(text, text) TO writ_app;

-- +goose Down
DROP FUNCTION social_account_held_elsewhere(text, text);
ALTER TABLE social_threads DROP COLUMN history_imported_at;
ALTER TABLE social_accounts
	DROP CONSTRAINT social_accounts_history_imported_when_done,
	DROP CONSTRAINT social_accounts_history_facebook_only,
	DROP COLUMN history_messages,
	DROP COLUMN history_conversations,
	DROP COLUMN history_imported_at,
	DROP COLUMN history_import;
