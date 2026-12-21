-- mailbox_emails is tenant-scoped, like mailboxes. The address, subject
-- and text are personal data: never log them.

-- name: CreateEmail :one
INSERT INTO mailbox_emails (tenant_id, user_id, person_id, case_id, agency_id, to_address, subject, body, status, send_after)
VALUES (current_tenant_id(), sqlc.arg(user_id), sqlc.arg(person_id), sqlc.narg(case_id), sqlc.narg(agency_id), sqlc.arg(to_address),
	sqlc.arg(subject), sqlc.arg(body), sqlc.arg(status), sqlc.narg(send_after))
RETURNING *;

-- PendingEmails is a writer's emails to a person that have not gone,
-- made since since, newest first.
-- name: PendingEmails :many
SELECT * FROM mailbox_emails
WHERE person_id = sqlc.arg(person_id) AND user_id = sqlc.arg(user_id) AND status <> 'sent'
	AND created_at >= sqlc.arg(since)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size);

-- name: GetEmailForUpdate :one
SELECT * FROM mailbox_emails WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: MarkEmailSending :exec
UPDATE mailbox_emails SET status = 'sending', send_after = NULL WHERE id = sqlc.arg(id);

-- name: MarkEmailWaiting :exec
UPDATE mailbox_emails SET status = 'waiting', send_after = sqlc.arg(send_after) WHERE id = sqlc.arg(id);

-- name: MarkEmailQueued :exec
UPDATE mailbox_emails SET status = 'queued', send_after = NULL WHERE id = sqlc.arg(id) AND status = 'sending';

-- name: MarkEmailFailed :exec
UPDATE mailbox_emails SET status = 'failed', failure = sqlc.arg(failure), send_after = NULL, finished_at = now()
WHERE id = sqlc.arg(id);

-- MarkEmailSent records the email as sent and blanks what the timeline
-- now holds.
-- name: MarkEmailSent :exec
UPDATE mailbox_emails SET status = 'sent', sent_at = sqlc.arg(sent_at), activity_id = sqlc.arg(activity_id),
	finished_at = now(), to_address = '', subject = '', body = '', send_after = NULL
WHERE id = sqlc.arg(id);

-- name: MovePersonEmails :execrows
UPDATE mailbox_emails SET person_id = sqlc.arg(to_person) WHERE person_id = sqlc.arg(from_person);

-- name: PurgeEmailsOf :execrows
DELETE FROM mailbox_emails WHERE person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeFinishedEmails :execrows
DELETE FROM mailbox_emails WHERE finished_at < sqlc.arg(before);
