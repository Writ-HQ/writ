-- Automatic messages (decision 0051). Every query runs inside
-- database.WithTenant, or database.WithSystem where Writ acts by itself.

-- name: ListAutomaticMessages :many
SELECT * FROM automatic_messages WHERE tenant_id = current_tenant_id() ORDER BY kind;

-- name: GetAutomaticMessage :one
SELECT * FROM automatic_messages WHERE tenant_id = current_tenant_id() AND kind = $1;

-- name: PutAutomaticMessage :one
INSERT INTO automatic_messages (tenant_id, kind, enabled, subject_en, body_en, subject_fr, body_fr, birthday_field_id, updated_by)
VALUES (current_tenant_id(), sqlc.arg(kind), sqlc.arg(enabled), sqlc.narg(subject_en), sqlc.narg(body_en),
	sqlc.narg(subject_fr), sqlc.narg(body_fr), sqlc.narg(birthday_field_id), sqlc.arg(updated_by))
ON CONFLICT (tenant_id, kind) DO UPDATE SET
	enabled = EXCLUDED.enabled, subject_en = EXCLUDED.subject_en, body_en = EXCLUDED.body_en,
	subject_fr = EXCLUDED.subject_fr, body_fr = EXCLUDED.body_fr,
	birthday_field_id = EXCLUDED.birthday_field_id, updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING *;

-- AutomaticMessagesOn lists every tenant's switches that are on, across
-- tenants, through the automatic_messages_on database function.
-- name: AutomaticMessagesOn :many
SELECT tenant_id::uuid AS tenant_id, kind::text AS kind FROM automatic_messages_on();

-- StartAutomaticSend records a message about to go. Nothing is returned
-- when one for the same occasion and address already exists, unless it
-- is waiting to be tried again: then it is taken, with a new token.
-- name: StartAutomaticSend :one
INSERT INTO automatic_sends (tenant_id, kind, occasion, person_id, user_id, email, language, unsubscribe_token_hash)
VALUES (current_tenant_id(), sqlc.arg(kind), sqlc.arg(occasion), sqlc.narg(person_id), sqlc.narg(user_id),
	sqlc.arg(email), sqlc.arg(language), sqlc.narg(unsubscribe_token_hash))
ON CONFLICT (tenant_id, kind, occasion, email) DO UPDATE SET
	status = 'sending', language = EXCLUDED.language,
	unsubscribe_token_hash = EXCLUDED.unsubscribe_token_hash, updated_at = now()
WHERE automatic_sends.status = 'retry'
RETURNING id;

-- name: FinishAutomaticSend :exec
UPDATE automatic_sends SET status = sqlc.arg(status), provider_id = sqlc.narg(provider_id),
	sent_at = CASE WHEN sqlc.arg(status)::text = 'sent' THEN now() END, updated_at = now()
WHERE id = sqlc.arg(id);

-- name: GetAutomaticSendForUpdate :one
SELECT * FROM automatic_sends WHERE id = $1 FOR UPDATE;

-- name: RecordAutomaticEvent :exec
UPDATE automatic_sends SET
	bounced_at = CASE WHEN sqlc.arg(kind)::text = 'bounced' THEN coalesce(bounced_at, sqlc.arg(at)::timestamptz) ELSE bounced_at END,
	complained_at = CASE WHEN sqlc.arg(kind)::text = 'complained' THEN coalesce(complained_at, sqlc.arg(at)::timestamptz) ELSE complained_at END,
	unsubscribed_at = CASE WHEN sqlc.arg(kind)::text = 'unsubscribed' THEN coalesce(unsubscribed_at, sqlc.arg(at)::timestamptz) ELSE unsubscribed_at END,
	updated_at = now()
WHERE id = sqlc.arg(id);

-- name: FindAutomaticUnsubscribe :one
SELECT tenant_id::uuid AS tenant_id, send_id::uuid AS send_id FROM find_automatic_unsubscribe(sqlc.arg(token_hash)::bytea);

-- CountAutomaticSends counts what each switch sent since a moment, for
-- the settings page.
-- name: CountAutomaticSends :many
SELECT kind, count(*)::int AS sent FROM automatic_sends
WHERE tenant_id = current_tenant_id() AND status = 'sent' AND sent_at >= sqlc.arg(since)
GROUP BY kind;
