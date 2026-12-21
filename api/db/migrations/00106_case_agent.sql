-- +goose Up

-- The case agent, part A (decision 0098): on cases a member starts it
-- on, it proposes one next step at a time for a person to approve.

-- Agencies a workspace writes to on behalf of the people it helps (owned
-- by the cases module): a name, the address the office writes to, and
-- how many days the agency usually takes to answer.
CREATE TABLE agencies (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 100 AND name = btrim(name)),
	email         text NOT NULL CHECK (length(email) BETWEEN 3 AND 254 AND email !~ '[[:space:][:cntrl:]]' AND position('@' in email) > 1),
	response_days integer NOT NULL CHECK (response_days BETWEEN 1 AND 90),
	deleted_at    timestamptz,
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT agencies_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE UNIQUE INDEX agencies_name_key ON agencies (tenant_id, lower(name)) WHERE deleted_at IS NULL;

CREATE TRIGGER agencies_set_updated_at BEFORE UPDATE ON agencies
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE agencies ENABLE ROW LEVEL SECURITY;
ALTER TABLE agencies FORCE ROW LEVEL SECURITY;
CREATE POLICY agencies_tenant_isolation ON agencies
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, INSERT, UPDATE ON agencies TO writ_app;

-- The cases the agent works (owned by the assist module): who started it
-- (it reads the case as them), whether it is working, the agency it is
-- writing to, and when it looks at the case again.
CREATE TABLE case_agents (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	case_id       uuid NOT NULL,
	started_by    uuid NOT NULL REFERENCES users (id),
	state         text NOT NULL CHECK (state IN ('active', 'paused', 'stopped')),
	agency_id     uuid,
	next_check_at timestamptz,
	-- Why it is waiting until next_check_at, as the agent wrote it.
	wait_reason   text NOT NULL DEFAULT '' CHECK (length(wait_reason) <= 300),
	last_run_at   timestamptz,
	last_outcome  text CHECK (last_outcome IN ('proposed', 'waiting', 'over_allowance', 'failed')),
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT case_agents_case_key UNIQUE (tenant_id, case_id),
	-- A case purged for good takes its agent with it.
	CONSTRAINT case_agents_case_fkey FOREIGN KEY (tenant_id, case_id) REFERENCES cases (tenant_id, id) ON DELETE CASCADE,
	CONSTRAINT case_agents_agency_fkey FOREIGN KEY (tenant_id, agency_id) REFERENCES agencies (tenant_id, id) ON DELETE SET NULL (agency_id)
);

CREATE TRIGGER case_agents_set_updated_at BEFORE UPDATE ON case_agents
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE case_agents ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_agents FORCE ROW LEVEL SECURITY;
CREATE POLICY case_agents_tenant_isolation ON case_agents
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, INSERT, UPDATE ON case_agents TO writ_app;

-- An email from a member's own mailbox may go to an agency on the list
-- instead of the person, about one of their cases.
ALTER TABLE mailbox_emails ADD COLUMN agency_id uuid;
ALTER TABLE mailbox_emails ADD CONSTRAINT mailbox_emails_agency_fkey
	FOREIGN KEY (tenant_id, agency_id) REFERENCES agencies (tenant_id, id) ON DELETE SET NULL (agency_id);
ALTER TABLE mailbox_emails ADD CONSTRAINT mailbox_emails_agency_case
	CHECK (agency_id IS NULL OR case_id IS NOT NULL OR status IN ('sent', 'failed'));
ALTER TABLE mailbox_emails DROP CONSTRAINT mailbox_emails_failure_check;
ALTER TABLE mailbox_emails ADD CONSTRAINT mailbox_emails_failure_check CHECK (failure IN (
	'mailbox_needs_reconnect', 'mailbox_disconnected', 'recipient_refused', 'sender_refused',
	'read_only', 'person_gone', 'address_gone', 'uncertain', 'failed', 'agency_gone'
));

-- +goose Down

UPDATE mailbox_emails SET failure = 'address_gone' WHERE failure = 'agency_gone';
ALTER TABLE mailbox_emails DROP CONSTRAINT mailbox_emails_failure_check;
ALTER TABLE mailbox_emails ADD CONSTRAINT mailbox_emails_failure_check CHECK (failure IN (
	'mailbox_needs_reconnect', 'mailbox_disconnected', 'recipient_refused', 'sender_refused',
	'read_only', 'person_gone', 'address_gone', 'uncertain', 'failed'
));
ALTER TABLE mailbox_emails DROP CONSTRAINT mailbox_emails_agency_case;
ALTER TABLE mailbox_emails DROP CONSTRAINT mailbox_emails_agency_fkey;
ALTER TABLE mailbox_emails DROP COLUMN agency_id;
DROP TABLE case_agents;
DROP TABLE agencies;
