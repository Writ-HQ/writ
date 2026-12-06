-- +goose Up

-- Email forwarded to a case (docs/decisions/0037). Owned by the cases
-- module.
--
-- case_mailboxes: each tenant's secret forwarding address, the part before
-- the @ (the domain is the server's INBOUND_DOMAIN). A member forwards a
-- constituent's email there from their own verified address.
CREATE TABLE case_mailboxes (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL UNIQUE REFERENCES tenants (id),
	local_part text NOT NULL UNIQUE CHECK (local_part ~ '^[a-z0-9][a-z0-9-]{10,62}[a-z0-9]$'),
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER case_mailboxes_set_updated_at BEFORE UPDATE ON case_mailboxes
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE case_mailboxes ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_mailboxes FORCE ROW LEVEL SECURITY;
CREATE POLICY case_mailboxes_tenant_isolation ON case_mailboxes
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, INSERT, UPDATE ON case_mailboxes TO writ_app;

-- An email arrives with an address and nothing else, so the tenant is not
-- known until it is found. As with find_social_account (migration 00026),
-- a narrow function looks up exactly one mailbox across tenants, through a
-- policy that applies to writ_owner only and only to the address being
-- looked up, and returns its tenant's id.
CREATE POLICY case_mailboxes_lookup ON case_mailboxes
	FOR SELECT TO writ_owner
	USING (local_part = NULLIF(current_setting('app.case_mailbox', true), ''));

-- +goose StatementBegin
CREATE FUNCTION find_case_mailbox(p_local_part text)
RETURNS uuid
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	found uuid;
BEGIN
	IF p_local_part IS NULL OR p_local_part !~ '^[a-z0-9][a-z0-9-]{10,62}[a-z0-9]$' THEN
		RETURN NULL;
	END IF;
	PERFORM set_config('app.case_mailbox', p_local_part, true);
	SELECT m.tenant_id INTO found FROM public.case_mailboxes m WHERE m.local_part = p_local_part;
	PERFORM set_config('app.case_mailbox', '', true);
	RETURN found;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_case_mailbox(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_case_mailbox(text) TO writ_app;

-- case_emails: what was forwarded. Its text is kept; its attachments are
-- listed, and those Writ keeps become the case's documents when it is
-- filed. Until then the whole message is in the file store under
-- tenants/<tenant id>/mail/<id>.eml (file_key); once filed it is not
-- needed, and goes.
CREATE TABLE case_emails (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	case_id      uuid,
	forwarded_by uuid NOT NULL REFERENCES users (id),
	message_id   text NOT NULL CHECK (length(message_id) BETWEEN 1 AND 998),
	subject      text NOT NULL CHECK (length(subject) <= 998),
	body         text NOT NULL CHECK (length(body) <= 200000),
	attachments  jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(attachments) = 'array'),
	file_key     text,
	received_at  timestamptz NOT NULL,
	filed_at     timestamptz,
	filed_by     uuid REFERENCES users (id),
	deleted_at   timestamptz,
	deleted_by   uuid REFERENCES users (id),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT case_emails_tenant_id_id_key UNIQUE (tenant_id, id),
	-- The same message forwarded twice, or delivered twice, is one email.
	CONSTRAINT case_emails_message_once UNIQUE (tenant_id, message_id),
	CONSTRAINT case_emails_case_fkey FOREIGN KEY (tenant_id, case_id) REFERENCES cases (tenant_id, id),
	CONSTRAINT case_emails_file_key_is_its_own CHECK (file_key IS NULL OR file_key = 'tenants/' || tenant_id || '/mail/' || id || '.eml'),
	-- Waiting to be filed: the message is kept. Filed: it is not.
	CONSTRAINT case_emails_kept_until_filed CHECK ((case_id IS NULL) = (file_key IS NOT NULL)),
	CONSTRAINT case_emails_filed_by_whom CHECK ((case_id IS NULL) = (filed_at IS NULL) AND (case_id IS NULL) = (filed_by IS NULL)),
	CONSTRAINT case_emails_deleted_by_whom CHECK ((deleted_at IS NULL) = (deleted_by IS NULL))
);

CREATE INDEX case_emails_case ON case_emails (case_id, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX case_emails_unfiled ON case_emails (tenant_id, id DESC) WHERE case_id IS NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX case_emails_file_key ON case_emails (file_key);

CREATE TRIGGER case_emails_set_updated_at BEFORE UPDATE ON case_emails
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE case_emails ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_emails FORCE ROW LEVEL SECURITY;
CREATE POLICY case_emails_tenant_isolation ON case_emails
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: rows go only through the purge tool.
GRANT SELECT, INSERT, UPDATE ON case_emails TO writ_app;

ALTER TABLE case_events DROP CONSTRAINT case_events_action_check;
ALTER TABLE case_events ADD CONSTRAINT case_events_action_check
	CHECK (action IN ('created', 'changed', 'note_added', 'deleted', 'restored', 'document_added', 'document_deleted', 'email_filed'));

-- +goose Down
-- Fails once an email has been filed on any case.
ALTER TABLE case_events DROP CONSTRAINT case_events_action_check;
ALTER TABLE case_events ADD CONSTRAINT case_events_action_check
	CHECK (action IN ('created', 'changed', 'note_added', 'deleted', 'restored', 'document_added', 'document_deleted'));
DROP TABLE case_emails;
DROP FUNCTION find_case_mailbox(text);
DROP TABLE case_mailboxes;
