-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them.

-- name: PurgeSuggestionsOf :execrows
DELETE FROM assist_suggestions
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeSuggestionsBefore :execrows
DELETE FROM assist_suggestions
WHERE tenant_id = current_tenant_id() AND created_at < sqlc.arg(before);

-- name: PurgeUsageBefore :execrows
DELETE FROM assist_usage
WHERE tenant_id = current_tenant_id() AND day < sqlc.arg(before);
