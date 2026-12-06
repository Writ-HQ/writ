-- Email forwarded to a case (docs/decisions/0037).

-- name: GetCaseMailbox :one
SELECT * FROM case_mailboxes WHERE tenant_id = current_tenant_id();

-- CreateCaseMailbox makes the tenant's mailbox unless it has one; no row
-- when it does.
-- name: CreateCaseMailbox :one
INSERT INTO case_mailboxes (tenant_id, local_part)
VALUES (current_tenant_id(), sqlc.arg(local_part))
ON CONFLICT (tenant_id) DO NOTHING
RETURNING *;

-- name: RotateCaseMailbox :one
UPDATE case_mailboxes SET local_part = sqlc.arg(local_part)
WHERE tenant_id = current_tenant_id()
RETURNING *;

-- FindCaseMailbox returns the tenant whose forwarding address this is,
-- across tenants, through the database function; null for none.
-- name: FindCaseMailbox :one
SELECT coalesce(find_case_mailbox(sqlc.arg(local_part)::text), '00000000-0000-0000-0000-000000000000')::uuid AS tenant_id;

-- name: GetCaseByNumber :one
SELECT * FROM cases WHERE number = sqlc.arg(number) AND deleted_at IS NULL;

-- AddCaseEmail records a forwarded email. No row when the tenant has it
-- already (the same Message-ID).
-- name: AddCaseEmail :one
INSERT INTO case_emails (id, tenant_id, case_id, forwarded_by, message_id, subject, body, attachments, file_key,
	received_at, filed_at, filed_by)
VALUES (sqlc.arg(id), current_tenant_id(), sqlc.narg(case_id), sqlc.arg(forwarded_by), sqlc.arg(message_id),
	sqlc.arg(subject), sqlc.arg(body), sqlc.arg(attachments), sqlc.narg(file_key), sqlc.arg(received_at),
	CASE WHEN sqlc.narg(case_id)::uuid IS NULL THEN NULL ELSE now() END, sqlc.narg(filed_by))
ON CONFLICT (tenant_id, message_id) DO NOTHING
RETURNING *;

-- ListCaseEmails returns one page of email, newest first: all, those not
-- filed, or one case's.
-- name: ListCaseEmails :many
SELECT * FROM case_emails
WHERE deleted_at IS NULL
	AND (sqlc.narg(filed)::boolean IS NULL OR (case_id IS NOT NULL) = sqlc.narg(filed)::boolean)
	AND (sqlc.narg(case_id)::uuid IS NULL OR case_id = sqlc.narg(case_id)::uuid)
	AND (sqlc.arg(before)::uuid = '00000000-0000-0000-0000-000000000000' OR id < sqlc.arg(before)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: GetCaseEmail :one
SELECT * FROM case_emails WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: GetCaseEmailForUpdate :one
SELECT * FROM case_emails WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- FileCaseEmail files an email not yet filed, and lets go of its message.
-- name: FileCaseEmail :one
UPDATE case_emails SET case_id = sqlc.arg(case_id), filed_at = now(), filed_by = sqlc.arg(filed_by), file_key = NULL
WHERE id = sqlc.arg(id) AND case_id IS NULL AND deleted_at IS NULL
RETURNING *;

-- name: DeleteCaseEmail :one
UPDATE case_emails SET deleted_at = now(), deleted_by = sqlc.arg(deleted_by)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- Queries for the purge tool only (cmd/purge, docs/decisions/0021).

-- PurgeCaseEmails removes the email on these cases (filed email keeps no
-- file).
-- name: PurgeCaseEmails :execrows
DELETE FROM case_emails
WHERE tenant_id = current_tenant_id() AND case_id = ANY(sqlc.arg(case_ids)::uuid[]);

-- PurgeOldCaseEmails removes email deleted before a time, and email never
-- filed that arrived before another, and returns the keys of the files
-- they held.
-- name: PurgeOldCaseEmails :many
DELETE FROM case_emails
WHERE tenant_id = current_tenant_id()
	AND (deleted_at < sqlc.arg(deleted_before) OR (case_id IS NULL AND received_at < sqlc.arg(unfiled_before)))
RETURNING file_key;
