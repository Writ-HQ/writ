-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them.

-- name: PurgeSuggestionsOf :execrows
DELETE FROM assist_suggestions
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeSuggestionsBefore :execrows
DELETE FROM assist_suggestions
WHERE tenant_id = current_tenant_id() AND created_at < sqlc.arg(before);

-- PurgeAssistantBefore deletes one assistant's suggestions made before a time.
-- name: PurgeAssistantBefore :execrows
DELETE FROM assist_suggestions
WHERE tenant_id = current_tenant_id() AND assistant = sqlc.arg(assistant) AND created_at < sqlc.arg(before);

-- name: PurgeUsageBefore :execrows
DELETE FROM assist_usage
WHERE tenant_id = current_tenant_id() AND day < sqlc.arg(before);

-- PurgeAskConversationsOf deletes the conversations that used the record
-- of any of these people; their messages go with them.
-- name: PurgeAskConversationsOf :execrows
DELETE FROM ask_conversations
WHERE tenant_id = current_tenant_id() AND person_ids && sqlc.arg(person_ids)::uuid[];

-- name: PurgeAskConversationsBefore :execrows
DELETE FROM ask_conversations
WHERE tenant_id = current_tenant_id() AND created_at < sqlc.arg(before);
