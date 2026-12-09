-- +goose Up

-- Owned by the messaging module (decision 0051): the switches for what
-- Writ sends by itself, and a record of every message they sent.
--
-- Both tables are tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from them. Messages' text and addresses are
-- personal data: never log them.

-- One row per tenant and switch, made the first time the switch is saved;
-- a switch with no row is off. A switch's text is the tenant's own, in
-- English, French or both. The case reminder's text is Writ's, so it has
-- none.
CREATE TABLE automatic_messages (
	id                uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id         uuid NOT NULL REFERENCES tenants (id),
	kind              text NOT NULL CHECK (kind IN ('welcome', 'birthday', 'case_quiet')),
	enabled           boolean NOT NULL DEFAULT false,
	subject_en        text CHECK (length(subject_en) BETWEEN 1 AND 200),
	body_en           text CHECK (length(body_en) BETWEEN 1 AND 20000),
	subject_fr        text CHECK (length(subject_fr) BETWEEN 1 AND 200),
	body_fr           text CHECK (length(body_fr) BETWEEN 1 AND 20000),
	-- The custom date field that holds birthdays (contacts' custom_fields,
	-- checked by the module, not by a foreign key across modules).
	birthday_field_id uuid,
	updated_by        uuid REFERENCES users (id),
	created_at        timestamptz NOT NULL DEFAULT now(),
	updated_at        timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT automatic_messages_one_per_kind UNIQUE (tenant_id, kind),
	CONSTRAINT automatic_messages_en_whole CHECK ((subject_en IS NULL) = (body_en IS NULL)),
	CONSTRAINT automatic_messages_fr_whole CHECK ((subject_fr IS NULL) = (body_fr IS NULL)),
	CONSTRAINT automatic_messages_text CHECK (
		kind = 'case_quiet' OR NOT enabled OR subject_en IS NOT NULL OR subject_fr IS NOT NULL),
	CONSTRAINT automatic_messages_birthday_field CHECK (
		kind <> 'birthday' OR NOT enabled OR birthday_field_id IS NOT NULL)
);

-- Every message a switch sent, or is sending. occasion makes each one at
-- most once (a row stuck in sending is never sent again): the signup a welcome is for, the year of a birthday, or a
-- case and the moment it went quiet. A message to a person carries an
-- unsubscribe token, as a mailing's does; a reminder to a member of the
-- team carries none.
CREATE TABLE automatic_sends (
	id                     uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id              uuid NOT NULL REFERENCES tenants (id),
	kind                   text NOT NULL CHECK (kind IN ('welcome', 'birthday', 'case_quiet')),
	occasion               text NOT NULL CHECK (length(occasion) BETWEEN 1 AND 100),
	person_id              uuid,
	user_id                uuid REFERENCES users (id),
	email                  text NOT NULL CHECK (length(email) BETWEEN 3 AND 320),
	language               text NOT NULL CHECK (language IN ('en', 'fr', 'both')),
	-- retry: the provider could not take it for now, and the next
	-- attempt sends it; failed: it never will be sent.
	status                 text NOT NULL DEFAULT 'sending' CHECK (status IN ('sending', 'retry', 'sent', 'failed')),
	unsubscribe_token_hash bytea UNIQUE CHECK (length(unsubscribe_token_hash) = 32),
	provider_id            text,
	sent_at                timestamptz,
	bounced_at             timestamptz,
	complained_at          timestamptz,
	unsubscribed_at        timestamptz,
	created_at             timestamptz NOT NULL DEFAULT now(),
	updated_at             timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT automatic_sends_once UNIQUE (tenant_id, kind, occasion, email),
	CONSTRAINT automatic_sends_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT automatic_sends_to_someone CHECK ((person_id IS NULL) <> (user_id IS NULL)),
	CONSTRAINT automatic_sends_person_can_unsubscribe CHECK (person_id IS NULL OR unsubscribe_token_hash IS NOT NULL)
);

CREATE INDEX automatic_sends_person ON automatic_sends (person_id) WHERE person_id IS NOT NULL;

ALTER TABLE automatic_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE automatic_messages FORCE ROW LEVEL SECURITY;
ALTER TABLE automatic_sends ENABLE ROW LEVEL SECURITY;
ALTER TABLE automatic_sends FORCE ROW LEVEL SECURITY;

CREATE POLICY automatic_messages_tenant_isolation ON automatic_messages
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY automatic_sends_tenant_isolation ON automatic_sends
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON automatic_messages, automatic_sends TO writ_app;

-- The purge erases a person's messages with them (decision 0021).
CREATE POLICY automatic_sends_purge ON automatic_sends
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- The worker finds which tenants have a switch on, once an hour, before
-- it knows any tenant: this function says only the tenants and switches,
-- for live tenants.
CREATE POLICY automatic_messages_scan ON automatic_messages
	FOR SELECT TO writ_owner
	USING (current_setting('app.automatic_scan', true) = 'on');

-- +goose StatementBegin
CREATE FUNCTION automatic_messages_on()
RETURNS TABLE (tenant_id uuid, kind text)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	PERFORM set_config('app.automatic_scan', 'on', true);
	RETURN QUERY
		SELECT m.tenant_id, m.kind FROM public.automatic_messages m
		WHERE m.enabled
		ORDER BY m.tenant_id, m.kind;
	PERFORM set_config('app.automatic_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION automatic_messages_on() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION automatic_messages_on() TO writ_app;

-- An unsubscribe link in an automatic message works as a mailing's does
-- (find_unsubscribe): the token is all it carries.
CREATE POLICY automatic_sends_unsubscribe_lookup ON automatic_sends
	FOR SELECT TO writ_owner
	USING (unsubscribe_token_hash = decode(NULLIF(current_setting('app.unsubscribe_token_hash', true), ''), 'hex'));

-- +goose StatementBegin
CREATE FUNCTION find_automatic_unsubscribe(p_token_hash bytea)
RETURNS TABLE (tenant_id uuid, send_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_token_hash IS NULL OR length(p_token_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.unsubscribe_token_hash', encode(p_token_hash, 'hex'), true);
	RETURN QUERY
		SELECT s.tenant_id, s.id FROM public.automatic_sends s
		WHERE s.unsubscribe_token_hash = p_token_hash;
	PERFORM set_config('app.unsubscribe_token_hash', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_automatic_unsubscribe(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_automatic_unsubscribe(bytea) TO writ_app;

-- +goose Down
DROP FUNCTION find_automatic_unsubscribe(bytea);
DROP FUNCTION automatic_messages_on();
DROP TABLE automatic_sends;
DROP TABLE automatic_messages;
