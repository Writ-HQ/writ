-- +goose Up

-- Owned by the cases module: casework, a constituent's request tracked to
-- the end (docs/decisions/0015). Everything here except ids, codes and
-- dates is personal data: never log it.
--
-- Every table is tenant-scoped under forced row-level security, with no
-- DELETE grant, and every link carries tenant_id in its foreign key.

-- Topics a tenant files cases under (immigration, passports, benefits),
-- unique by name in a tenant, ignoring case.
CREATE TABLE case_topics (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 60 AND name = btrim(name)),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT case_topics_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE UNIQUE INDEX case_topics_name_key ON case_topics (tenant_id, lower(name)) WHERE deleted_at IS NULL;

-- Each tenant numbers its cases 1, 2, 3, so that a case can be named on
-- the phone. The counter row is locked while a number is taken.
CREATE TABLE case_counters (
	tenant_id   uuid PRIMARY KEY REFERENCES tenants (id),
	last_number bigint NOT NULL CHECK (last_number > 0),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cases (
	id               uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id        uuid NOT NULL REFERENCES tenants (id),
	number           bigint NOT NULL CHECK (number > 0),
	-- The constituent the case is for. Their record may later be deleted;
	-- the case stays.
	person_id        uuid NOT NULL,
	topic_id         uuid,
	-- What the person needs, in a line.
	summary          text NOT NULL CHECK (length(summary) BETWEEN 1 AND 200 AND summary = btrim(summary)),
	status           text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'waiting', 'closed')),
	-- The member of the team who owns the case.
	assignee_id      uuid REFERENCES users (id),
	due_on           date,
	-- The government agency involved, the contact there, and the agency's
	-- own reference for the file.
	agency           text CHECK (length(agency) BETWEEN 1 AND 100 AND agency = btrim(agency)),
	agency_contact   text CHECK (length(agency_contact) BETWEEN 1 AND 200 AND agency_contact = btrim(agency_contact)),
	agency_reference text CHECK (length(agency_reference) BETWEEN 1 AND 100 AND agency_reference = btrim(agency_reference)),
	-- The person's permission for the office to act for them, and the
	-- day it was given.
	consent_to_act    text NOT NULL DEFAULT 'none' CHECK (consent_to_act IN ('none', 'verbal', 'written')),
	consent_to_act_on date,
	closed_at        timestamptz,
	-- When anything last happened on the case: a change or a note.
	last_activity_at timestamptz NOT NULL DEFAULT now(),
	created_by       uuid REFERENCES users (id),
	deleted_at       timestamptz,
	created_at       timestamptz NOT NULL DEFAULT now(),
	updated_at       timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT cases_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT cases_number_key UNIQUE (tenant_id, number),
	CONSTRAINT cases_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT cases_topic_fkey FOREIGN KEY (tenant_id, topic_id) REFERENCES case_topics (tenant_id, id),
	CONSTRAINT cases_closed_when_closed CHECK ((status = 'closed') = (closed_at IS NOT NULL)),
	CONSTRAINT cases_consent_to_act_dated CHECK ((consent_to_act = 'none') = (consent_to_act_on IS NULL))
);

CREATE INDEX cases_list_order ON cases (tenant_id, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX cases_person ON cases (person_id) WHERE deleted_at IS NULL;
CREATE INDEX cases_assignee ON cases (assignee_id) WHERE deleted_at IS NULL AND status <> 'closed';

-- Notes on a case, oldest first. Not changed once written.
CREATE TABLE case_notes (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	case_id    uuid NOT NULL,
	author_id  uuid REFERENCES users (id),
	body       text NOT NULL CHECK (length(body) BETWEEN 1 AND 10000 AND body = btrim(body)),
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT case_notes_case_fkey FOREIGN KEY (tenant_id, case_id) REFERENCES cases (tenant_id, id)
);

CREATE INDEX case_notes_case ON case_notes (case_id, id);

-- Every change to a case, append-only like audit_log: who did what, and
-- for changes, each field's value before and after. Policies for SELECT
-- and INSERT only, so no updated_at.
CREATE TABLE case_events (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	case_id    uuid NOT NULL,
	actor_id   uuid REFERENCES users (id),
	action     text NOT NULL CHECK (action IN ('created', 'changed', 'note_added', 'deleted', 'restored')),
	changes    jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(changes) = 'object'),
	created_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT case_events_case_fkey FOREIGN KEY (tenant_id, case_id) REFERENCES cases (tenant_id, id)
);

CREATE INDEX case_events_case ON case_events (case_id, id DESC);

CREATE TRIGGER case_topics_set_updated_at BEFORE UPDATE ON case_topics
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER case_counters_set_updated_at BEFORE UPDATE ON case_counters
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER cases_set_updated_at BEFORE UPDATE ON cases
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER case_notes_set_updated_at BEFORE UPDATE ON case_notes
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE case_topics ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_topics FORCE ROW LEVEL SECURITY;
ALTER TABLE case_counters ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_counters FORCE ROW LEVEL SECURITY;
ALTER TABLE cases ENABLE ROW LEVEL SECURITY;
ALTER TABLE cases FORCE ROW LEVEL SECURITY;
ALTER TABLE case_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_notes FORCE ROW LEVEL SECURITY;
ALTER TABLE case_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_events FORCE ROW LEVEL SECURITY;

CREATE POLICY case_topics_tenant_isolation ON case_topics
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY case_counters_tenant_isolation ON case_counters
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY cases_tenant_isolation ON cases
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY case_notes_tenant_isolation ON case_notes
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY case_events_tenant_select ON case_events
	FOR SELECT USING (tenant_id = current_tenant_id());
CREATE POLICY case_events_tenant_insert ON case_events
	FOR INSERT WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE anywhere; case_events is insert-only.
GRANT SELECT, INSERT, UPDATE ON case_topics, case_counters, cases, case_notes TO writ_app;
GRANT SELECT, INSERT ON case_events TO writ_app;

-- +goose Down
DROP TABLE case_events;
DROP TABLE case_notes;
DROP TABLE cases;
DROP TABLE case_counters;
DROP TABLE case_topics;
