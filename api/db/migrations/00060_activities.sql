-- +goose Up

-- Owned by the activities module (decision 0054): calls, meetings, visits,
-- letters and notes on a person's record.
--
-- Tenant-scoped, under forced row-level security; writ_app may not
-- DELETE: removing an activity sets deleted_at, and only the purge tool
-- deletes rows. The summary and details are personal data: never log
-- them.
CREATE TABLE activities (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	person_id   uuid NOT NULL,
	kind        text NOT NULL CHECK (kind IN ('call', 'meeting', 'visit', 'email', 'letter', 'note', 'other')),
	-- One line: what it was about.
	summary     text NOT NULL CHECK (
		length(summary) BETWEEN 1 AND 200 AND summary = btrim(summary) AND summary !~ '[[:cntrl:]]'
	),
	details     text NOT NULL DEFAULT '' CHECK (length(details) <= 10000),
	occurred_at timestamptz NOT NULL,
	recorded_by uuid REFERENCES users (id),
	deleted_at  timestamptz,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT activities_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT activities_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	-- Something that happened, not something planned (that is a task).
	CONSTRAINT activities_not_in_future CHECK (occurred_at <= created_at + interval '5 minutes'),
	CONSTRAINT activities_not_ancient CHECK (occurred_at >= timestamptz '1900-01-01 00:00:00Z')
);

-- The timeline reads a person's activities newest first.
CREATE INDEX activities_timeline ON activities (person_id, occurred_at DESC, id DESC) WHERE deleted_at IS NULL;
-- Retention finds those deleted long ago.
CREATE INDEX activities_deleted ON activities (deleted_at) WHERE deleted_at IS NOT NULL;

CREATE TRIGGER activities_set_updated_at BEFORE UPDATE ON activities
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE activities ENABLE ROW LEVEL SECURITY;
ALTER TABLE activities FORCE ROW LEVEL SECURITY;

CREATE POLICY activities_tenant_isolation ON activities
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON activities TO writ_app;

-- +goose Down
DROP TABLE activities;
