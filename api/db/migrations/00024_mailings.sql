-- +goose Up

-- Mailings (docs/decisions/0022), owned by the messaging module: email
-- written by the team in English, French or both, sent to the people of a
-- list (or everyone) who can be emailed, one person at a time by the
-- background worker, with one-click unsubscribe.

-- Who a tenant's email is from: the name in the From header, the address
-- replies go to, and the postal address the law (CASL) requires in every
-- message. Nothing can be sent until they are set.
CREATE TABLE mail_settings (
	id             uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id      uuid NOT NULL UNIQUE REFERENCES tenants (id),
	from_name      text NOT NULL CHECK (length(from_name) BETWEEN 1 AND 100 AND from_name = btrim(from_name)
		AND from_name !~ '[[:cntrl:]]'),
	reply_to       text NOT NULL CHECK (length(reply_to) BETWEEN 3 AND 254 AND reply_to !~ '[[:space:][:cntrl:]]'),
	postal_address text NOT NULL CHECK (length(postal_address) BETWEEN 1 AND 300 AND postal_address = btrim(postal_address)),
	updated_by     uuid NOT NULL REFERENCES users (id),
	created_at     timestamptz NOT NULL DEFAULT now(),
	updated_at     timestamptz NOT NULL DEFAULT now()
);

-- A mailing is written as a draft, then sent once. Sending copies its
-- audience into mailing_recipients; the content can no longer change.
CREATE TABLE mailings (
	id              uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id       uuid NOT NULL REFERENCES tenants (id),
	status          text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sending', 'sent', 'cancelled')),
	-- The team's own name for it; recipients never see it.
	name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 200 AND name = btrim(name)),
	subject_en      text CHECK (length(subject_en) BETWEEN 1 AND 200 AND subject_en !~ '[[:cntrl:]]'),
	body_en         text CHECK (length(body_en) BETWEEN 1 AND 50000),
	subject_fr      text CHECK (length(subject_fr) BETWEEN 1 AND 200 AND subject_fr !~ '[[:cntrl:]]'),
	body_fr         text CHECK (length(body_fr) BETWEEN 1 AND 50000),
	-- NULL means everyone.
	list_id         uuid,
	-- Only people who opted in to email, or everyone who has not opted
	-- out. People who opted out, and addresses that bounced or
	-- complained, never get it.
	require_opt_in  boolean NOT NULL DEFAULT true,
	recipient_count integer CHECK (recipient_count >= 0),
	created_by      uuid NOT NULL REFERENCES users (id),
	sent_by         uuid REFERENCES users (id),
	started_at      timestamptz,
	finished_at     timestamptz,
	deleted_at      timestamptz,
	created_at      timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT mailings_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT mailings_list_fkey FOREIGN KEY (tenant_id, list_id) REFERENCES lists (tenant_id, id),
	CONSTRAINT mailings_en_whole CHECK ((subject_en IS NULL) = (body_en IS NULL)),
	CONSTRAINT mailings_fr_whole CHECK ((subject_fr IS NULL) = (body_fr IS NULL)),
	CONSTRAINT mailings_sent_has_content CHECK (status = 'draft' OR subject_en IS NOT NULL OR subject_fr IS NOT NULL),
	CONSTRAINT mailings_sent_has_sender CHECK ((status = 'draft') = (sent_by IS NULL)),
	CONSTRAINT mailings_only_drafts_deleted CHECK (deleted_at IS NULL OR status = 'draft')
);

CREATE INDEX mailings_list_order ON mailings (tenant_id, id DESC) WHERE deleted_at IS NULL;

-- One row per person a mailing went to, made when it was sent. email is
-- the address used then, kept so that a bounce or complaint can be
-- matched to it; it is personal data. The unsubscribe token is made when
-- the message is sent, and only its hash is kept.
CREATE TABLE mailing_recipients (
	id                     uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id              uuid NOT NULL REFERENCES tenants (id),
	mailing_id             uuid NOT NULL,
	person_id              uuid NOT NULL,
	email                  text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
	-- Which version they get: theirs, or both when their language is not
	-- known and the mailing has both.
	language               text NOT NULL CHECK (language IN ('en', 'fr', 'both')),
	status                 text NOT NULL DEFAULT 'queued'
		CHECK (status IN ('queued', 'sending', 'sent', 'failed', 'cancelled')),
	provider_id            text CHECK (length(provider_id) BETWEEN 1 AND 200),
	unsubscribe_token_hash bytea UNIQUE CHECK (length(unsubscribe_token_hash) = 32),
	sent_at                timestamptz,
	delivered_at           timestamptz,
	bounced_at             timestamptz,
	complained_at          timestamptz,
	opened_at              timestamptz,
	clicked_at             timestamptz,
	unsubscribed_at        timestamptz,
	created_at             timestamptz NOT NULL DEFAULT now(),
	updated_at             timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT mailing_recipients_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT mailing_recipients_once UNIQUE (mailing_id, person_id),
	CONSTRAINT mailing_recipients_mailing_fkey FOREIGN KEY (tenant_id, mailing_id) REFERENCES mailings (tenant_id, id),
	CONSTRAINT mailing_recipients_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT mailing_recipients_sent_has_token CHECK (status IN ('queued', 'cancelled') OR unsubscribe_token_hash IS NOT NULL)
);

CREATE INDEX mailing_recipients_queue ON mailing_recipients (mailing_id, id) WHERE status = 'queued';
CREATE INDEX mailing_recipients_person ON mailing_recipients (person_id);

-- Addresses never to email again in this tenant, after a permanent bounce
-- or a complaint. Kept as a hash of the tenant and the address in lower
-- case, so the list holds no address in the clear.
CREATE TABLE email_suppressions (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	address_hash bytea NOT NULL CHECK (length(address_hash) = 32),
	reason       text NOT NULL CHECK (reason IN ('bounced', 'complained')),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT email_suppressions_once UNIQUE (tenant_id, address_hash)
);

CREATE TRIGGER mail_settings_set_updated_at BEFORE UPDATE ON mail_settings
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER mailings_set_updated_at BEFORE UPDATE ON mailings
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER mailing_recipients_set_updated_at BEFORE UPDATE ON mailing_recipients
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER email_suppressions_set_updated_at BEFORE UPDATE ON email_suppressions
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE mail_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE mail_settings FORCE ROW LEVEL SECURITY;
ALTER TABLE mailings ENABLE ROW LEVEL SECURITY;
ALTER TABLE mailings FORCE ROW LEVEL SECURITY;
ALTER TABLE mailing_recipients ENABLE ROW LEVEL SECURITY;
ALTER TABLE mailing_recipients FORCE ROW LEVEL SECURITY;
ALTER TABLE email_suppressions ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_suppressions FORCE ROW LEVEL SECURITY;

CREATE POLICY mail_settings_tenant_isolation ON mail_settings
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY mailings_tenant_isolation ON mailings
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY mailing_recipients_tenant_isolation ON mailing_recipients
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY email_suppressions_tenant_isolation ON email_suppressions
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: mailings are marked deleted; recipients go only with the
-- person, through the purge tool (decision 0021).
GRANT SELECT, INSERT, UPDATE ON mail_settings, mailings, mailing_recipients TO writ_app;
GRANT SELECT, INSERT ON email_suppressions TO writ_app;

-- The purge tool removes a person's recipient rows with them.
CREATE POLICY mailing_recipients_purge ON mailing_recipients
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- An unsubscribe link carries a token and nothing else: the tenant is not
-- known until the token is found. find_unsubscribe looks up exactly one
-- token's recipient across tenants, like provision_user and
-- set_account_disabled, through a policy that applies to writ_owner only
-- and only to the token being looked up. It returns ids, and the caller
-- continues inside that tenant.
CREATE POLICY mailing_recipients_unsubscribe_lookup ON mailing_recipients
	FOR SELECT TO writ_owner
	USING (unsubscribe_token_hash = decode(NULLIF(current_setting('app.unsubscribe_token_hash', true), ''), 'hex'));

-- +goose StatementBegin
CREATE FUNCTION find_unsubscribe(p_token_hash bytea)
RETURNS TABLE (tenant_id uuid, recipient_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_token_hash IS NULL OR length(p_token_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.unsubscribe_token_hash', encode(p_token_hash, 'hex'), true);
	RETURN QUERY
		SELECT r.tenant_id, r.id FROM public.mailing_recipients r
		WHERE r.unsubscribe_token_hash = p_token_hash;
	PERFORM set_config('app.unsubscribe_token_hash', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_unsubscribe(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_unsubscribe(bytea) TO writ_app;

-- A complaint to the mail provider ("this is spam") withdraws consent to
-- email, recorded as its own source.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'other'
));

-- +goose Down
-- Fails once a complaint has been recorded.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'other'
));
DROP FUNCTION find_unsubscribe(bytea);
DROP TABLE email_suppressions;
DROP TABLE mailing_recipients;
DROP TABLE mailings;
DROP TABLE mail_settings;
