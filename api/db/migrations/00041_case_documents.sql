-- +goose Up

-- Documents on a case (docs/decisions/0036): a bill, a signed consent
-- form, an agency's letter. Owned by the cases module. The file itself is
-- in the file store (decision 0032) under
-- tenants/<tenant id>/cases/<case id>/<id>.<pdf|jpg|png|heic>, checked here
-- as for imports, exports and pictures, so a row can only ever point at
-- its own file in its own tenant's and case's folder.
--
-- A document cannot be opened until the malware scan has passed
-- (scan_status 'clean'; 'unscanned' only with files in a folder, in
-- development). 'infected' keeps the row, so the case says what happened,
-- but its file is deleted at once. Deleting a document marks it; the
-- purge tool removes the row and its file later, and removes the documents
-- of a case closed longer than the retention period.

CREATE TABLE case_documents (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	case_id      uuid NOT NULL,
	name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 200 AND btrim(name) <> ''),
	file_key     text NOT NULL,
	content_type text NOT NULL CHECK (content_type IN ('application/pdf', 'image/jpeg', 'image/png', 'image/heic')),
	byte_size    integer NOT NULL CHECK (byte_size BETWEEN 1 AND 5242880),
	scan_status  text NOT NULL CHECK (scan_status IN ('pending', 'clean', 'infected', 'failed', 'unscanned')),
	scanned_at   timestamptz,
	uploaded_by  uuid NOT NULL REFERENCES users (id),
	deleted_at   timestamptz,
	deleted_by   uuid REFERENCES users (id),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT case_documents_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT case_documents_case_fkey FOREIGN KEY (tenant_id, case_id) REFERENCES cases (tenant_id, id),
	CONSTRAINT case_documents_file_key_is_its_own CHECK (file_key = 'tenants/' || tenant_id || '/cases/' || case_id || '/' || id ||
		CASE content_type WHEN 'application/pdf' THEN '.pdf' WHEN 'image/jpeg' THEN '.jpg'
			WHEN 'image/png' THEN '.png' ELSE '.heic' END),
	CONSTRAINT case_documents_scanned_when_scanned CHECK ((scan_status IN ('pending', 'unscanned')) = (scanned_at IS NULL)),
	CONSTRAINT case_documents_deleted_by_whom CHECK ((deleted_at IS NULL) = (deleted_by IS NULL))
);

CREATE INDEX case_documents_case ON case_documents (case_id, id DESC) WHERE deleted_at IS NULL;
-- The scan's result names the file, not the row.
CREATE UNIQUE INDEX case_documents_file_key ON case_documents (file_key);

CREATE TRIGGER case_documents_set_updated_at BEFORE UPDATE ON case_documents
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE case_documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE case_documents FORCE ROW LEVEL SECURITY;

-- For every role, writ_owner's purge included: only the transaction's tenant.
CREATE POLICY case_documents_tenant_isolation ON case_documents
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: rows go only through the purge tool.
GRANT SELECT, INSERT, UPDATE ON case_documents TO writ_app;

-- A case's history says when a document was added or deleted.
ALTER TABLE case_events DROP CONSTRAINT case_events_action_check;
ALTER TABLE case_events ADD CONSTRAINT case_events_action_check
	CHECK (action IN ('created', 'changed', 'note_added', 'deleted', 'restored', 'document_added', 'document_deleted'));

-- +goose Down
-- Fails once a document has been added or deleted on any case.
ALTER TABLE case_events DROP CONSTRAINT case_events_action_check;
ALTER TABLE case_events ADD CONSTRAINT case_events_action_check
	CHECK (action IN ('created', 'changed', 'note_added', 'deleted', 'restored'));
-- The files stay in the store; the bucket keeps them until removed by hand.
DROP TABLE case_documents;
