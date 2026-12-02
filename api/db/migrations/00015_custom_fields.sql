-- +goose Up

-- Owned by the contacts module. Fields a tenant adds to its people, and
-- each person's values (docs/decisions/0014).

-- A field's kind decides what its values may be. It never changes, so
-- values never have to be converted; a trigger refuses it from every role.
CREATE TABLE custom_fields (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	label      text NOT NULL CHECK (length(label) BETWEEN 1 AND 60 AND label = btrim(label)),
	kind       text NOT NULL CHECK (kind IN ('text', 'number', 'date', 'yes_no', 'choice')),
	-- The choices of a choice field, in order; empty for any other kind.
	options    text[] NOT NULL DEFAULT '{}' CHECK (cardinality(options) <= 50),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT custom_fields_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT custom_fields_options_only_for_choice CHECK ((kind = 'choice') = (cardinality(options) > 0))
);

CREATE UNIQUE INDEX custom_fields_label_key ON custom_fields (tenant_id, lower(label)) WHERE deleted_at IS NULL;

-- +goose StatementBegin
CREATE FUNCTION custom_fields_reject_kind_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'a custom field''s kind cannot be changed'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER custom_fields_kind_is_fixed
	BEFORE UPDATE ON custom_fields
	FOR EACH ROW
	WHEN (OLD.kind IS DISTINCT FROM NEW.kind)
	EXECUTE FUNCTION custom_fields_reject_kind_change();

-- One row per person and field, changed in place. value is NULL when the
-- field has been cleared, so nothing is ever deleted. The contacts module
-- checks a value against its field's kind. Values are personal data.
CREATE TABLE person_field_values (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	person_id  uuid NOT NULL,
	field_id   uuid NOT NULL,
	value      jsonb CHECK (value IS NULL OR jsonb_typeof(value) IN ('string', 'number', 'boolean')),
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT person_field_values_person_fkey FOREIGN KEY (tenant_id, person_id)
		REFERENCES people (tenant_id, id),
	CONSTRAINT person_field_values_field_fkey FOREIGN KEY (tenant_id, field_id)
		REFERENCES custom_fields (tenant_id, id),
	CONSTRAINT person_field_values_person_field_key UNIQUE (person_id, field_id)
);

CREATE INDEX person_field_values_field ON person_field_values (field_id);

CREATE TRIGGER custom_fields_set_updated_at BEFORE UPDATE ON custom_fields
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER person_field_values_set_updated_at BEFORE UPDATE ON person_field_values
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE custom_fields ENABLE ROW LEVEL SECURITY;
ALTER TABLE custom_fields FORCE ROW LEVEL SECURITY;
ALTER TABLE person_field_values ENABLE ROW LEVEL SECURITY;
ALTER TABLE person_field_values FORCE ROW LEVEL SECURITY;

CREATE POLICY custom_fields_tenant_isolation ON custom_fields
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY person_field_values_tenant_isolation ON person_field_values
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE.
GRANT SELECT, INSERT, UPDATE ON custom_fields, person_field_values TO writ_app;

-- +goose Down
DROP TABLE person_field_values;
DROP TABLE custom_fields;
DROP FUNCTION custom_fields_reject_kind_change();
