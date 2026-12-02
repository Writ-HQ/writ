-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- name: PurgeSecurityEventsBefore :execrows
DELETE FROM security_events WHERE created_at < sqlc.arg(before);
