-- Invitations to Writ itself (decision 0105).

-- name: PlatformWorkspaceInvitations :many
SELECT * FROM workspace_invitations
WHERE sqlc.narg(before_id)::uuid IS NULL OR id < sqlc.narg(before_id)::uuid
ORDER BY id DESC
LIMIT sqlc.arg(row_limit);

-- LockWorkspaceInvitations makes invitations to one address wait for each
-- other, so the second replaces the first.
-- name: LockWorkspaceInvitations :exec
SELECT pg_advisory_xact_lock(hashtextextended('workspace_invitations:' || lower(sqlc.arg(email)::text), 0));

-- name: ReplaceWorkspaceInvitation :execrows
UPDATE workspace_invitations SET revoked_at = now(), updated_at = now()
WHERE lower(email) = lower(sqlc.arg(email)) AND revoked_at IS NULL AND used_at IS NULL;

-- name: InsertWorkspaceInvitation :one
INSERT INTO workspace_invitations (email, language, token_hash, invited_by, expires_at)
VALUES (sqlc.arg(email), sqlc.arg(language), sqlc.arg(token_hash), current_user_id(), sqlc.arg(expires_at))
RETURNING *;

-- name: RevokeWorkspaceInvitation :execrows
UPDATE workspace_invitations SET revoked_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND revoked_at IS NULL AND used_at IS NULL AND expires_at > now();

-- NameWorkspaceInvitation lets this transaction see one invitation.
-- name: NameWorkspaceInvitation :exec
SELECT set_config('app.workspace_invitation_id', sqlc.arg(id)::text, true);

-- name: IssueWorkspaceInvitationEmail :one
UPDATE workspace_invitations SET token_hash = sqlc.arg(token_hash), email_tried_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND email_tried_at IS NULL
  AND revoked_at IS NULL AND used_at IS NULL AND expires_at > now()
RETURNING *;

-- name: MarkWorkspaceInvitationEmailed :exec
UPDATE workspace_invitations SET emailed_at = now(), updated_at = now() WHERE id = sqlc.arg(id);

-- name: MarkWorkspaceInvitationRejected :exec
UPDATE workspace_invitations SET email_rejected_at = now(), updated_at = now() WHERE id = sqlc.arg(id);

-- name: ReleaseWorkspaceInvitationEmail :exec
UPDATE workspace_invitations SET email_tried_at = NULL, updated_at = now() WHERE id = sqlc.arg(id);

-- name: WorkspaceInvitationIsTo :one
SELECT workspace_invitation_is_to(sqlc.arg(token_hash), sqlc.arg(email));

-- name: HasWorkspaceInvitation :one
SELECT has_workspace_invitation();

-- name: UseWorkspaceInvitation :one
SELECT use_workspace_invitation();

-- PurgeWorkspaceInvitations removes those that ended before the time.
-- name: PurgeWorkspaceInvitations :execrows
DELETE FROM workspace_invitations WHERE COALESCE(used_at, revoked_at, expires_at) < sqlc.arg(before)::timestamptz;
