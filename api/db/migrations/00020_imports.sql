-- +goose Up

-- Owned by the imports module: CSV imports of people, in four steps:
-- upload, check, commit (a background job), and undo (docs/decisions/0019).
--
-- The file is kept here, in the tenant's own row under row-level
-- security, rather than in object storage, which Writ does not have yet.
-- It and the check's preview are personal data: never log them.
CREATE TABLE imports (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	status        text NOT NULL CHECK (status IN ('uploaded', 'checked', 'committing', 'committed', 'undone', 'failed')),
	-- The file as UTF-8, its delimiter, its header and its number of rows.
	file          bytea NOT NULL CHECK (length(file) BETWEEN 1 AND 5242880),
	delimiter     text NOT NULL CHECK (delimiter IN (',', ';', E'\t')),
	columns       jsonb NOT NULL CHECK (jsonb_typeof(columns) = 'array'),
	row_count     integer NOT NULL CHECK (row_count BETWEEN 1 AND 10000),
	-- Set by the check: which column is what, the options, and the result.
	mapping       jsonb,
	options       jsonb,
	check_result  jsonb,
	-- Set by the commit and the undo.
	created_count integer,
	skipped_count integer,
	undone_count  integer,
	committed_at  timestamptz,
	undone_at     timestamptz,
	created_by    uuid NOT NULL REFERENCES users (id),
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT imports_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE INDEX imports_list_order ON imports (tenant_id, id DESC);

CREATE TRIGGER imports_set_updated_at BEFORE UPDATE ON imports
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE imports FORCE ROW LEVEL SECURITY;

CREATE POLICY imports_tenant_isolation ON imports
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE.
GRANT SELECT, INSERT, UPDATE ON imports TO writ_app;

-- Owned by the contacts module: which import created a person, so that
-- the import can be undone whole.
ALTER TABLE people ADD COLUMN import_id uuid;
ALTER TABLE people ADD CONSTRAINT people_import_fkey FOREIGN KEY (tenant_id, import_id)
	REFERENCES imports (tenant_id, id);
CREATE INDEX people_import ON people (import_id) WHERE import_id IS NOT NULL;

-- +goose Down
DROP INDEX people_import;
ALTER TABLE people DROP CONSTRAINT people_import_fkey;
ALTER TABLE people DROP COLUMN import_id;
DROP TABLE imports;
