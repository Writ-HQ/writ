-- +goose Up

-- Owned by the contacts module. Lists that update themselves: a name and
-- a saved filter over the tenant's people, evaluated whenever the list is
-- read (docs/decisions/0017). Volunteers see only the lists they are
-- assigned.

CREATE TABLE lists (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 80 AND name = btrim(name)),
	-- The filter, as the contacts module wrote it after checking it. It
	-- names tags and fields by id, never people.
	filter     jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(filter) = 'object'),
	created_by uuid REFERENCES users (id),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT lists_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE UNIQUE INDEX lists_name_key ON lists (tenant_id, lower(name)) WHERE deleted_at IS NULL;

-- Who a list is assigned to. Taking someone off sets deleted_at; putting
-- them back adds a row.
CREATE TABLE list_assignments (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	list_id    uuid NOT NULL,
	user_id    uuid NOT NULL REFERENCES users (id),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT list_assignments_list_fkey FOREIGN KEY (tenant_id, list_id) REFERENCES lists (tenant_id, id)
);

CREATE UNIQUE INDEX list_assignments_key ON list_assignments (list_id, user_id) WHERE deleted_at IS NULL;
CREATE INDEX list_assignments_user ON list_assignments (user_id) WHERE deleted_at IS NULL;

CREATE TRIGGER lists_set_updated_at BEFORE UPDATE ON lists
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER list_assignments_set_updated_at BEFORE UPDATE ON list_assignments
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE lists ENABLE ROW LEVEL SECURITY;
ALTER TABLE lists FORCE ROW LEVEL SECURITY;
ALTER TABLE list_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE list_assignments FORCE ROW LEVEL SECURITY;

CREATE POLICY lists_tenant_isolation ON lists
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY list_assignments_tenant_isolation ON list_assignments
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE.
GRANT SELECT, INSERT, UPDATE ON lists, list_assignments TO writ_app;

-- +goose Down
DROP TABLE list_assignments;
DROP TABLE lists;
