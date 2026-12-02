-- +goose Up

-- Owned by the exports module: spreadsheets of people that owners and
-- admins download (docs/decisions/0020). A background job writes the
-- file; it can be downloaded by the person who asked for it for 24 hours,
-- after which another job empties it.
--
-- The file is kept here, in the tenant's own row under row-level
-- security, until Writ has object storage (docs/before-launch.md). It is
-- personal data: never log it.
CREATE TABLE exports (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	status       text NOT NULL CHECK (status IN ('preparing', 'ready', 'failed', 'expired')),
	-- The list exported, or NULL for everyone.
	list_id      uuid,
	-- The language of the column headings and of words in the cells.
	language     text NOT NULL CHECK (language IN ('en', 'fr')),
	-- Set when the file is ready, and emptied when it expires.
	file         bytea CHECK (length(file) BETWEEN 1 AND 52428800),
	people_count integer CHECK (people_count >= 0),
	size_bytes   integer CHECK (size_bytes >= 0),
	-- Why a failed export failed: too_large, not_allowed (the person who
	-- asked is no longer an owner or admin), list_deleted, or error (the
	-- job failed every attempt).
	failure      text CHECK (failure IN ('too_large', 'not_allowed', 'list_deleted', 'error')),
	ready_at     timestamptz,
	expires_at   timestamptz,
	created_by   uuid NOT NULL REFERENCES users (id),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT exports_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT exports_list_fkey FOREIGN KEY (tenant_id, list_id) REFERENCES lists (tenant_id, id),
	-- Only a ready export holds a file.
	CONSTRAINT exports_file_when_ready CHECK ((status = 'ready') = (file IS NOT NULL)),
	CONSTRAINT exports_failure_when_failed CHECK ((status = 'failed') = (failure IS NOT NULL))
);

CREATE INDEX exports_list_order ON exports (tenant_id, id DESC);

CREATE TRIGGER exports_set_updated_at BEFORE UPDATE ON exports
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE exports ENABLE ROW LEVEL SECURITY;
ALTER TABLE exports FORCE ROW LEVEL SECURITY;

CREATE POLICY exports_tenant_isolation ON exports
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: an expired export keeps its row, without the file.
GRANT SELECT, INSERT, UPDATE ON exports TO writ_app;

-- +goose Down
DROP TABLE exports;
