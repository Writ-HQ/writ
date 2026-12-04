-- +goose Up

-- Import uploads and export files move out of the database into the file
-- store, S3 when deployed (decision 0032). Each row keeps the key of its
-- file instead of the file. The key is fixed by the tenant and the row
-- (files.ImportKey, files.ExportKey), and checked here, so a row can only
-- ever point at its own tenant's folder.
--
-- Files already in the database are not copied: nothing is deployed yet.
-- Imports that still needed theirs expire (as the purge would), one being
-- committed fails, and ready exports expire; their counts stay.

UPDATE imports SET status = 'expired',
	check_result = CASE WHEN check_result IS NULL THEN NULL
		ELSE jsonb_set(check_result, '{preview}', '[]'::jsonb) END
WHERE status IN ('uploaded', 'checked');
UPDATE imports SET status = 'failed' WHERE status = 'committing';

ALTER TABLE imports DROP CONSTRAINT imports_file_while_needed;
ALTER TABLE imports DROP COLUMN file;
ALTER TABLE imports ADD COLUMN file_key text;
ALTER TABLE imports ADD CONSTRAINT imports_file_key_is_its_own
	CHECK (file_key IS NULL OR file_key = 'tenants/' || tenant_id || '/imports/' || id || '.csv');
ALTER TABLE imports ADD CONSTRAINT imports_file_while_needed
	CHECK (file_key IS NOT NULL OR status IN ('committed', 'undone', 'failed', 'expired'));

UPDATE exports SET status = 'expired' WHERE status = 'ready';
-- A preparing export's job writes into file_key once it runs.

ALTER TABLE exports DROP CONSTRAINT exports_file_when_ready;
ALTER TABLE exports DROP COLUMN file;
ALTER TABLE exports ADD COLUMN file_key text;
ALTER TABLE exports ADD CONSTRAINT exports_file_key_is_its_own
	CHECK (file_key IS NULL OR file_key = 'tenants/' || tenant_id || '/exports/' || id || '.csv');
ALTER TABLE exports ADD CONSTRAINT exports_file_when_ready CHECK ((status = 'ready') = (file_key IS NOT NULL));

-- +goose Down
-- The files themselves stay in the store; the rows lose them.
UPDATE imports SET status = 'expired' WHERE status IN ('uploaded', 'checked');
UPDATE imports SET status = 'failed' WHERE status = 'committing';
UPDATE exports SET status = 'expired' WHERE status = 'ready';
ALTER TABLE imports DROP CONSTRAINT imports_file_while_needed;
ALTER TABLE imports DROP CONSTRAINT imports_file_key_is_its_own;
ALTER TABLE imports DROP COLUMN file_key;
ALTER TABLE imports ADD COLUMN file bytea CHECK (length(file) BETWEEN 1 AND 5242880);
ALTER TABLE imports ADD CONSTRAINT imports_file_while_needed
	CHECK (file IS NOT NULL OR status IN ('committed', 'undone', 'failed', 'expired'));
ALTER TABLE exports DROP CONSTRAINT exports_file_when_ready;
ALTER TABLE exports DROP CONSTRAINT exports_file_key_is_its_own;
ALTER TABLE exports DROP COLUMN file_key;
ALTER TABLE exports ADD COLUMN file bytea CHECK (length(file) BETWEEN 1 AND 52428800);
ALTER TABLE exports ADD CONSTRAINT exports_file_when_ready CHECK ((status = 'ready') = (file IS NOT NULL));
