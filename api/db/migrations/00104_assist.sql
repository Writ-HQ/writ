-- +goose Up

-- Owned by the assist module (decision 0094): AI assistants that suggest,
-- and a person who decides.
--
-- All three tables are tenant-scoped, under forced row-level security.
-- writ_app may not DELETE: only the purge tool removes rows.

-- Which assistants a workspace has switched on. A missing row is off.
CREATE TABLE assist_settings (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	assistant   text NOT NULL CHECK (assistant ~ '^[a-z][a-z_]{1,39}$'),
	enabled     boolean NOT NULL DEFAULT false,
	changed_by  uuid REFERENCES users (id),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT assist_settings_one_per_assistant UNIQUE (tenant_id, assistant)
);

-- What an assistant proposes: a drafted reply, a case, a warning. It is
-- data, not an action: approving it runs the module's normal path. The
-- body is the assistant's work and may hold personal data: never log it.
CREATE TABLE assist_suggestions (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	assistant   text NOT NULL CHECK (assistant ~ '^[a-z][a-z_]{1,39}$'),
	-- What it is about, such as ('mailing', <id>): checked by the module
	-- that owns the subject, not by a foreign key.
	subject_type text NOT NULL CHECK (subject_type ~ '^[a-z][a-z_]{1,39}$'),
	subject_id  uuid NOT NULL,
	-- The person it concerns, if any, so that erasing them removes it.
	person_id   uuid,
	status      text NOT NULL DEFAULT 'pending'
		CHECK (status IN ('pending', 'approved', 'dismissed', 'expired')),
	body        jsonb NOT NULL CHECK (jsonb_typeof(body) = 'object' AND octet_length(body::text) <= 65536),
	-- Who started the work; NULL for work the workspace's switch started.
	requested_by uuid REFERENCES users (id),
	decided_by  uuid REFERENCES users (id),
	decided_at  timestamptz,
	expires_at  timestamptz NOT NULL,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT assist_suggestions_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT assist_suggestions_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT assist_suggestions_decided CHECK ((status IN ('approved', 'dismissed')) = (decided_at IS NOT NULL)),
	CONSTRAINT assist_suggestions_decider CHECK (decided_at IS NOT NULL OR decided_by IS NULL)
);

CREATE INDEX assist_suggestions_subject ON assist_suggestions (tenant_id, subject_type, subject_id, id DESC);
CREATE INDEX assist_suggestions_pending ON assist_suggestions (tenant_id, assistant, id DESC) WHERE status = 'pending';
CREATE INDEX assist_suggestions_person ON assist_suggestions (person_id) WHERE person_id IS NOT NULL;
CREATE INDEX assist_suggestions_created ON assist_suggestions (created_at);

-- Tokens a workspace used, per day and model size, for the monthly cap
-- and for cost. Counts only.
CREATE TABLE assist_usage (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	day           date NOT NULL,
	size          text NOT NULL CHECK (size IN ('fast', 'strong')),
	calls         bigint NOT NULL DEFAULT 0 CHECK (calls >= 0),
	input_tokens  bigint NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
	output_tokens bigint NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT assist_usage_one_per_day UNIQUE (tenant_id, day, size)
);

CREATE TRIGGER assist_settings_set_updated_at BEFORE UPDATE ON assist_settings
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER assist_suggestions_set_updated_at BEFORE UPDATE ON assist_suggestions
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER assist_usage_set_updated_at BEFORE UPDATE ON assist_usage
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE assist_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE assist_settings FORCE ROW LEVEL SECURITY;
ALTER TABLE assist_suggestions ENABLE ROW LEVEL SECURITY;
ALTER TABLE assist_suggestions FORCE ROW LEVEL SECURITY;
ALTER TABLE assist_usage ENABLE ROW LEVEL SECURITY;
ALTER TABLE assist_usage FORCE ROW LEVEL SECURITY;

CREATE POLICY assist_settings_tenant_isolation ON assist_settings
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY assist_suggestions_tenant_isolation ON assist_suggestions
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY assist_usage_tenant_isolation ON assist_usage
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON assist_settings, assist_suggestions, assist_usage TO writ_app;

-- +goose Down
DROP TABLE assist_usage;
DROP TABLE assist_suggestions;
DROP TABLE assist_settings;
