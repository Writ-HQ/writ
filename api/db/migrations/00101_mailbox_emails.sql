-- +goose Up

-- One-to-one email from a person's own mailbox (decision 0086, part 3):
-- written in Writ to one of a person's addresses, sent by a River job
-- from the writer's connected mailbox and never from Writ's address.
-- Once sent, its subject and text live on the person's timeline as an
-- email activity and are blanked here; a row that has not gone keeps
-- them so the writer can see what did not go. The address, subject and
-- text are personal data: never log them.
CREATE TABLE mailbox_emails (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	-- The writer, whose mailbox sends it.
	user_id     uuid NOT NULL REFERENCES users (id),
	person_id   uuid NOT NULL,
	case_id     uuid,
	to_address  text NOT NULL CHECK (length(to_address) <= 254 AND to_address !~ '[[:space:][:cntrl:]]'),
	subject     text NOT NULL CHECK (length(subject) <= 200 AND subject = btrim(subject) AND subject !~ '[[:cntrl:]]'),
	body        text NOT NULL CHECK (length(body) <= 10000),
	status      text NOT NULL CHECK (status IN ('queued', 'waiting', 'sending', 'sent', 'failed')),
	failure     text CHECK (failure IN (
		'mailbox_needs_reconnect', 'mailbox_disconnected', 'recipient_refused', 'sender_refused',
		'read_only', 'person_gone', 'address_gone', 'uncertain', 'failed'
	)),
	-- When a waiting email goes: the start of the next day on the
	-- workspace's clock.
	send_after  timestamptz,
	activity_id uuid,
	sent_at     timestamptz,
	-- When it was sent or failed, for the purge.
	finished_at timestamptz,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT mailbox_emails_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT mailbox_emails_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	-- A case purged later leaves the email about no case.
	CONSTRAINT mailbox_emails_case_fkey FOREIGN KEY (tenant_id, case_id) REFERENCES cases (tenant_id, id) ON DELETE SET NULL (case_id),
	CONSTRAINT mailbox_emails_failed_why CHECK ((status = 'failed') = (failure IS NOT NULL)),
	CONSTRAINT mailbox_emails_sent_when CHECK ((status = 'sent') = (sent_at IS NOT NULL AND activity_id IS NOT NULL)),
	CONSTRAINT mailbox_emails_finished_when CHECK ((status IN ('sent', 'failed')) = (finished_at IS NOT NULL)),
	-- Sent: blanked. Otherwise: whole.
	CONSTRAINT mailbox_emails_blank_once_sent CHECK (
		CASE WHEN status = 'sent' THEN to_address = '' AND subject = '' AND body = ''
		ELSE length(to_address) >= 3 AND length(subject) >= 1 AND length(body) >= 1 END
	)
);

CREATE INDEX mailbox_emails_by_person ON mailbox_emails (tenant_id, person_id, user_id, created_at DESC);
CREATE INDEX mailbox_emails_finished ON mailbox_emails (tenant_id, finished_at) WHERE finished_at IS NOT NULL;

CREATE TRIGGER mailbox_emails_set_updated_at BEFORE UPDATE ON mailbox_emails
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE mailbox_emails ENABLE ROW LEVEL SECURITY;
ALTER TABLE mailbox_emails FORCE ROW LEVEL SECURITY;

CREATE POLICY mailbox_emails_tenant_isolation ON mailbox_emails
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON mailbox_emails TO writ_app;

CREATE POLICY mailbox_emails_purge ON mailbox_emails
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- A case's history records an email sent about it.
ALTER TABLE case_events DROP CONSTRAINT case_events_action_check;
ALTER TABLE case_events ADD CONSTRAINT case_events_action_check
	CHECK (action IN ('created', 'changed', 'note_added', 'deleted', 'restored', 'document_added', 'document_deleted', 'email_filed', 'email_sent'));

-- +goose Down

DELETE FROM case_events WHERE action = 'email_sent';
ALTER TABLE case_events DROP CONSTRAINT case_events_action_check;
ALTER TABLE case_events ADD CONSTRAINT case_events_action_check
	CHECK (action IN ('created', 'changed', 'note_added', 'deleted', 'restored', 'document_added', 'document_deleted', 'email_filed'));
DROP TABLE mailbox_emails;
