-- +goose Up
-- Reusable mail templates (decision 0050), owned by the messaging module:
-- a name and the English and French text a new mailing can start from.
-- Starting from one copies its text into the draft; nothing links them
-- afterwards.

CREATE TABLE mail_templates (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200 AND name = btrim(name)),
	subject_en text CHECK (length(subject_en) BETWEEN 1 AND 200 AND subject_en !~ '[[:cntrl:]]'),
	body_en    text CHECK (length(body_en) BETWEEN 1 AND 50000),
	subject_fr text CHECK (length(subject_fr) BETWEEN 1 AND 200 AND subject_fr !~ '[[:cntrl:]]'),
	body_fr    text CHECK (length(body_fr) BETWEEN 1 AND 50000),
	created_by uuid NOT NULL REFERENCES users (id),
	updated_by uuid NOT NULL REFERENCES users (id),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT mail_templates_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT mail_templates_en_whole CHECK ((subject_en IS NULL) = (body_en IS NULL)),
	CONSTRAINT mail_templates_fr_whole CHECK ((subject_fr IS NULL) = (body_fr IS NULL)),
	CONSTRAINT mail_templates_has_content CHECK (subject_en IS NOT NULL OR subject_fr IS NOT NULL)
);

CREATE INDEX mail_templates_list_order ON mail_templates (tenant_id, id DESC) WHERE deleted_at IS NULL;

CREATE TRIGGER mail_templates_set_updated_at BEFORE UPDATE ON mail_templates
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE mail_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE mail_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY mail_templates_tenant_isolation ON mail_templates
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON mail_templates TO writ_app;

-- +goose Down
DROP TABLE mail_templates;
