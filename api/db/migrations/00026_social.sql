-- +goose Up

-- The social inbox (docs/decisions/0024), owned by the social module:
-- Facebook Pages and Instagram accounts a tenant has connected, and the
-- conversations people start with them through Messenger and Instagram
-- direct messages.

-- A Facebook Page or an Instagram professional account. Connecting it again
-- after it was disconnected reuses the row, so its conversations stay with
-- it. Never deleted.
CREATE TABLE social_accounts (
	id              uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id       uuid NOT NULL REFERENCES tenants (id),
	platform        text NOT NULL CHECK (platform IN ('facebook', 'instagram')),
	-- Meta's id for the Page or account.
	external_id     text NOT NULL CHECK (external_id ~ '^[0-9]{1,30}$'),
	name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
	status          text NOT NULL DEFAULT 'connected' CHECK (status IN ('connected', 'disconnected')),
	-- The Page's access token, sealed by the application (AES-GCM, with
	-- SOCIAL_TOKEN_KEY), so that a copy of the database alone cannot be
	-- used to act as the Page. Forgotten on disconnecting.
	access_token    bytea,
	connected_by    uuid NOT NULL REFERENCES users (id),
	connected_at    timestamptz NOT NULL DEFAULT now(),
	disconnected_at timestamptz,
	created_at      timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT social_accounts_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT social_accounts_once_per_tenant UNIQUE (tenant_id, platform, external_id),
	CONSTRAINT social_accounts_token_while_connected CHECK (
		(status = 'connected' AND access_token IS NOT NULL AND disconnected_at IS NULL)
		OR (status = 'disconnected' AND access_token IS NULL AND disconnected_at IS NOT NULL))
);

-- One tenant at a time. A Page's messages go to one tenant only, so an
-- office's Page cannot also be a campaign's (decision 0008). A unique
-- index applies across tenants whatever the policies say.
CREATE UNIQUE INDEX social_accounts_connected_once ON social_accounts (platform, external_id)
	WHERE status = 'connected';

-- A conversation with one person on one account. Deleting one (for a
-- person who asks to be forgotten) marks it; the purge tool removes it.
CREATE TABLE social_threads (
	id               uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id        uuid NOT NULL REFERENCES tenants (id),
	account_id       uuid NOT NULL,
	-- Meta's id for the person on this Page or account (page-scoped or
	-- Instagram-scoped): the same person has a different one elsewhere.
	participant_id   text NOT NULL CHECK (participant_id ~ '^[0-9]{1,30}$'),
	participant_name text CHECK (length(participant_name) BETWEEN 1 AND 200),
	person_id        uuid,
	status           text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done')),
	unread           boolean NOT NULL DEFAULT true,
	last_message_at  timestamptz NOT NULL,
	-- The person's last message: replies are allowed for 24 hours after.
	last_inbound_at  timestamptz,
	deleted_at       timestamptz,
	created_at       timestamptz NOT NULL DEFAULT now(),
	updated_at       timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT social_threads_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT social_threads_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES social_accounts (tenant_id, id),
	CONSTRAINT social_threads_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id)
);

CREATE UNIQUE INDEX social_threads_one_per_participant ON social_threads (account_id, participant_id)
	WHERE deleted_at IS NULL;
CREATE INDEX social_threads_inbox_order ON social_threads (tenant_id, last_message_at DESC, id DESC)
	WHERE deleted_at IS NULL;
CREATE INDEX social_threads_person ON social_threads (person_id);

-- One message, from the person (in) or from the Page or account (out).
-- Writ keeps the text and the kinds of attachments, not the files.
CREATE TABLE social_messages (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	thread_id   uuid NOT NULL,
	account_id  uuid NOT NULL,
	direction   text NOT NULL CHECK (direction IN ('in', 'out')),
	-- Meta's id for the message; empty for a reply not yet sent.
	external_id text CHECK (length(external_id) BETWEEN 1 AND 300),
	text        text CHECK (length(text) BETWEEN 1 AND 2000),
	attachments text[] NOT NULL DEFAULT '{}' CHECK (cardinality(attachments) <= 10),
	status      text NOT NULL CHECK (status IN ('received', 'queued', 'sending', 'sent', 'failed')),
	failure     text CHECK (failure IN ('window_closed', 'rejected', 'disconnected', 'unknown')),
	-- Who on the team wrote a reply sent through Writ.
	sent_by     uuid REFERENCES users (id),
	occurred_at timestamptz NOT NULL,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT social_messages_tenant_id_id_key UNIQUE (tenant_id, id),
	-- Meta sends a message again when unsure it was taken; it is kept once.
	CONSTRAINT social_messages_once UNIQUE (account_id, external_id),
	CONSTRAINT social_messages_thread_fkey FOREIGN KEY (tenant_id, thread_id) REFERENCES social_threads (tenant_id, id),
	CONSTRAINT social_messages_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES social_accounts (tenant_id, id),
	CONSTRAINT social_messages_direction_status CHECK (
		(direction = 'in' AND status = 'received' AND sent_by IS NULL AND external_id IS NOT NULL)
		OR (direction = 'out' AND status <> 'received')),
	CONSTRAINT social_messages_failure_when_failed CHECK ((status = 'failed') = (failure IS NOT NULL))
);

CREATE INDEX social_messages_thread_order ON social_messages (thread_id, occurred_at DESC, id DESC);

CREATE TRIGGER social_accounts_set_updated_at BEFORE UPDATE ON social_accounts
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER social_threads_set_updated_at BEFORE UPDATE ON social_threads
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER social_messages_set_updated_at BEFORE UPDATE ON social_messages
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE social_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE social_accounts FORCE ROW LEVEL SECURITY;
ALTER TABLE social_threads ENABLE ROW LEVEL SECURITY;
ALTER TABLE social_threads FORCE ROW LEVEL SECURITY;
ALTER TABLE social_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE social_messages FORCE ROW LEVEL SECURITY;

CREATE POLICY social_accounts_tenant_isolation ON social_accounts
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY social_threads_tenant_isolation ON social_threads
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY social_messages_tenant_isolation ON social_messages
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: accounts are disconnected and conversations marked deleted;
-- rows go only through the purge tool.
GRANT SELECT, INSERT, UPDATE ON social_accounts, social_threads, social_messages TO writ_app;

CREATE POLICY social_threads_purge ON social_threads
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());
CREATE POLICY social_messages_purge ON social_messages
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- Meta's webhook names a Page or account and nothing else, so the tenant is
-- not known until it is found. As with find_unsubscribe (migration 00024),
-- a narrow function looks up exactly one connected account across
-- tenants, through a policy that applies to writ_owner only and only to
-- the account being looked up, and returns ids.
CREATE POLICY social_accounts_webhook_lookup ON social_accounts
	FOR SELECT TO writ_owner
	USING (platform = NULLIF(current_setting('app.social_platform', true), '')
		AND external_id = NULLIF(current_setting('app.social_external_id', true), ''));

-- +goose StatementBegin
CREATE FUNCTION find_social_account(p_platform text, p_external_id text)
RETURNS TABLE (tenant_id uuid, account_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_platform IS NULL OR p_platform NOT IN ('facebook', 'instagram')
		OR p_external_id IS NULL OR p_external_id !~ '^[0-9]{1,30}$' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.social_platform', p_platform, true);
	PERFORM set_config('app.social_external_id', p_external_id, true);
	RETURN QUERY
		SELECT a.tenant_id, a.id FROM public.social_accounts a
		WHERE a.platform = p_platform AND a.external_id = p_external_id AND a.status = 'connected';
	PERFORM set_config('app.social_platform', '', true);
	PERFORM set_config('app.social_external_id', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_social_account(text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_social_account(text, text) TO writ_app;

-- +goose Down
DROP FUNCTION find_social_account(text, text);
DROP TABLE social_messages;
DROP TABLE social_threads;
DROP TABLE social_accounts;
