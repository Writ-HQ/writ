-- Documents on a case (docs/decisions/0036).

-- name: AddCaseDocument :one
INSERT INTO case_documents (id, tenant_id, case_id, name, file_key, content_type, byte_size, scan_status, uploaded_by)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.arg(case_id), sqlc.arg(name), sqlc.arg(file_key),
	sqlc.arg(content_type), sqlc.arg(byte_size), sqlc.arg(scan_status), sqlc.arg(uploaded_by))
RETURNING *;

-- ListCaseDocuments returns one page of a case's documents, oldest first.
-- name: ListCaseDocuments :many
SELECT * FROM case_documents
WHERE case_id = sqlc.arg(case_id) AND deleted_at IS NULL AND id > sqlc.arg(after)::uuid
ORDER BY id
LIMIT sqlc.arg(page_size);

-- name: GetCaseDocument :one
SELECT * FROM case_documents
WHERE id = sqlc.arg(id) AND case_id = sqlc.arg(case_id) AND deleted_at IS NULL;

-- name: DeleteCaseDocument :one
UPDATE case_documents SET deleted_at = now(), deleted_by = sqlc.arg(deleted_by)
WHERE id = sqlc.arg(id) AND case_id = sqlc.arg(case_id) AND deleted_at IS NULL
RETURNING *;

-- RecordDocumentScan sets a waiting document's scan result, found by its
-- file. A result for a document already scanned, or none, changes nothing.
-- name: RecordDocumentScan :one
UPDATE case_documents SET scan_status = sqlc.arg(scan_status), scanned_at = now()
WHERE file_key = sqlc.arg(file_key) AND scan_status = 'pending'
RETURNING *;

-- Queries for the purge tool only (cmd/purge, docs/decisions/0021).

-- PurgeCaseDocuments removes the documents of these cases and returns
-- their files' keys.
-- name: PurgeCaseDocuments :many
DELETE FROM case_documents
WHERE tenant_id = current_tenant_id() AND case_id = ANY(sqlc.arg(case_ids)::uuid[])
RETURNING file_key;

-- PurgeOldCaseDocuments removes the documents deleted before a time, and
-- those of cases closed before another, and returns their files' keys.
-- name: PurgeOldCaseDocuments :many
DELETE FROM case_documents d
WHERE d.tenant_id = current_tenant_id()
	AND (d.deleted_at < sqlc.arg(deleted_before)
		OR d.case_id IN (SELECT c.id FROM cases c
			WHERE c.tenant_id = current_tenant_id() AND c.status = 'closed' AND c.closed_at < sqlc.arg(closed_before)))
RETURNING d.file_key;
