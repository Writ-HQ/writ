-- The assist module's queries (decision 0094). Each runs inside
-- database.WithTenant, so row-level security keeps it to one tenant.

-- name: ListSettings :many
SELECT * FROM assist_settings ORDER BY assistant;

-- name: SetSetting :one
INSERT INTO assist_settings (tenant_id, assistant, enabled, changed_by)
VALUES (current_tenant_id(), sqlc.arg(assistant), sqlc.arg(enabled), sqlc.arg(changed_by))
ON CONFLICT (tenant_id, assistant) DO UPDATE SET enabled = EXCLUDED.enabled, changed_by = EXCLUDED.changed_by
RETURNING *;

-- name: IsEnabled :one
SELECT EXISTS (SELECT 1 FROM assist_settings WHERE assistant = sqlc.arg(assistant) AND enabled);

-- name: CreateSuggestion :one
INSERT INTO assist_suggestions (tenant_id, assistant, subject_type, subject_id, person_id, body, requested_by, expires_at)
VALUES (current_tenant_id(), sqlc.arg(assistant), sqlc.arg(subject_type), sqlc.arg(subject_id), sqlc.narg(person_id),
	sqlc.arg(body), sqlc.narg(requested_by), sqlc.arg(expires_at))
RETURNING *;

-- name: GetSuggestion :one
SELECT * FROM assist_suggestions WHERE id = sqlc.arg(id);

-- name: GetSuggestionForUpdate :one
SELECT * FROM assist_suggestions WHERE id = sqlc.arg(id) FOR UPDATE;

-- DecideSuggestion approves or dismisses a suggestion still waiting and
-- not run out; no row means it was not.
-- name: DecideSuggestion :one
UPDATE assist_suggestions SET status = sqlc.arg(status), decided_by = sqlc.arg(decided_by), decided_at = now()
WHERE id = sqlc.arg(id) AND status = 'pending' AND expires_at > now()
RETURNING *;

-- ListSuggestions is one page of an assistant's suggestions, newest
-- first, before the cursor's. A waiting one past its time shows as
-- expired. The subject and the status filter apply when given.
-- name: ListSuggestions :many
SELECT * FROM assist_suggestions
WHERE assistant = ANY(sqlc.arg(assistants)::text[])
	AND (sqlc.narg(subject_type)::text IS NULL OR (subject_type = sqlc.narg(subject_type)::text AND subject_id = sqlc.narg(subject_id)::uuid))
	AND (sqlc.narg(pending)::bool IS NULL
		OR (sqlc.narg(pending)::bool AND status = 'pending' AND expires_at > now())
		OR (NOT sqlc.narg(pending)::bool AND NOT (status = 'pending' AND expires_at > now())))
	AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: AddUsage :exec
INSERT INTO assist_usage (tenant_id, day, size, calls, input_tokens, output_tokens)
VALUES (current_tenant_id(), sqlc.arg(day), sqlc.arg(size), 1, sqlc.arg(input_tokens), sqlc.arg(output_tokens))
ON CONFLICT (tenant_id, day, size) DO UPDATE SET calls = assist_usage.calls + 1,
	input_tokens = assist_usage.input_tokens + EXCLUDED.input_tokens,
	output_tokens = assist_usage.output_tokens + EXCLUDED.output_tokens;

-- TokensSince is the workspace's tokens, input and output, since a day.
-- name: TokensSince :one
SELECT coalesce(sum(input_tokens + output_tokens), 0)::bigint FROM assist_usage WHERE day >= sqlc.arg(since);

-- ReopenSuggestion puts an approved suggestion back to waiting, when
-- applying it failed.
-- name: ReopenSuggestion :exec
UPDATE assist_suggestions SET status = 'pending', decided_by = NULL, decided_at = NULL
WHERE id = sqlc.arg(id) AND status = 'approved';

-- SetSuggestionBody records what applying part of a suggestion made, so
-- applying it again does not make it twice.
-- name: SetSuggestionBody :exec
UPDATE assist_suggestions SET body = sqlc.arg(body), person_id = sqlc.narg(person_id)
WHERE id = sqlc.arg(id);

-- AssistantsOn lists the live workspaces with an assistant on, across
-- workspaces, through the database function.
-- name: AssistantsOn :many
SELECT tenant_id::uuid AS tenant_id, time_zone::text AS time_zone FROM assistants_on(sqlc.arg(assistant)::text);

-- SuggestionExists says whether the workspace has a suggestion from an
-- assistant about a subject, decided or not.
-- name: SuggestionExists :one
SELECT EXISTS (
	SELECT 1 FROM assist_suggestions
	WHERE assistant = sqlc.arg(assistant) AND subject_type = sqlc.arg(subject_type) AND subject_id = sqlc.arg(subject_id)
) AS found;
