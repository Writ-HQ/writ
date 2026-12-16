-- users is under row-level security. Apart from ProvisionUser, every query
-- here must run inside database.WithUser or database.WithTenant.

-- ProvisionUser finds or creates the user for an identity provider subject
-- at login. It calls the provision_user database function, the one path
-- that is not subject to the users policies (see migration 00006), so it
-- needs no user context. Pass an external_auth_id from a verified token
-- only. An existing user is returned unchanged. email is NULL when the
-- address is not known.
-- name: ProvisionUser :one
SELECT * FROM provision_user(
	sqlc.arg(external_auth_id),
	sqlc.narg(email),
	sqlc.arg(display_name),
	sqlc.arg(locale)
);

-- GetUser returns the caller's own row, or a member of the current tenant.
-- name: GetUser :one
SELECT * FROM users
WHERE id = $1;

-- UpdateCurrentUserProfile changes the caller's own row; row-level security
-- allows no other.
-- name: UpdateCurrentUserProfile :execrows
UPDATE users
SET display_name = $1, locale = $2
WHERE id = current_user_id();

-- SyncCurrentUserProfile stores what the identity provider's userinfo
-- endpoint returned and marks the profile as fresh. A NULL argument leaves
-- that column as it is. synced_at is the API's clock, the same clock that
-- later decides whether the profile is stale. Runs inside
-- database.WithUser.
-- name: SyncCurrentUserProfile :one
UPDATE users
SET email             = COALESCE(sqlc.narg(email), email),
    display_name      = COALESCE(sqlc.narg(display_name), display_name),
    locale            = COALESCE(sqlc.narg(locale), locale),
    profile_synced_at = sqlc.arg(synced_at)::timestamptz
WHERE id = current_user_id()
RETURNING *;

-- ListPeopleByID returns who the given users are, for other modules to
-- show: a team list, say. Run it inside database.WithTenant, where
-- row-level security shows the caller themselves and the members of the
-- current tenant (users_tenant_member_select). Ids it may not see are
-- simply left out. Only the columns another member may see are read.
-- name: ListPeopleByID :many
SELECT id, email, display_name FROM users
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- ListUserIDsByEmail returns the users the transaction may see with the
-- given address, whatever its case. Inside database.WithTenant that is
-- the caller and the current tenant's members, so it can tell whether an
-- address is on the team but never whether it is anywhere else in Writ.
-- name: ListUserIDsByEmail :many
SELECT id FROM users
WHERE lower(email) = lower(sqlc.arg(email));

-- SetAccountDisabled locks or unlocks the account with an email address,
-- for a platform administrator (migration 00022). No row means there is no
-- such account.
-- name: SetAccountDisabled :one
SELECT a.user_id::uuid AS user_id, a.locked::boolean AS locked
FROM set_account_disabled(sqlc.arg(email)::text, sqlc.arg(disabled)::boolean, sqlc.arg(reason)::text) AS a;

-- ListActiveUserIDsByEmail is ListUserIDsByEmail without the accounts
-- locked (disabled_at).
-- name: ListActiveUserIDsByEmail :many
SELECT id FROM users
WHERE lower(email) = lower(sqlc.arg(email)) AND disabled_at IS NULL;

-- LockCurrentUser holds the caller's own row until the transaction ends,
-- so that two changes to how they sign in happen one after the other. It
-- does not hold up rows that only refer to the user.
-- name: LockCurrentUser :one
SELECT id FROM users WHERE id = current_user_id() FOR NO KEY UPDATE;

-- SetCurrentUserEmail stores the caller's address, as the identity
-- provider has verified it. The rest of the profile stays as it is, and
-- as stale as it is.
-- name: SetCurrentUserEmail :exec
UPDATE users SET email = sqlc.arg(email) WHERE id = current_user_id();

-- SetCurrentUserAvatar sets or clears (NULL) the caller's chosen face.
-- Runs inside database.WithUser.
-- name: SetCurrentUserAvatar :execrows
UPDATE users
SET avatar = sqlc.narg(avatar)
WHERE id = current_user_id();

-- SetCurrentUserTourSeen records that the caller finished or skipped the
-- welcome tour. The first time is kept. Runs inside database.WithUser.
-- name: SetCurrentUserTourSeen :execrows
UPDATE users
SET tour_seen_at = COALESCE(tour_seen_at, now())
WHERE id = current_user_id();

-- EndCurrentUserSessions refuses every sign-in of the caller's that
-- started before now (decision 0069). Runs inside database.WithUser.
-- name: EndCurrentUserSessions :exec
UPDATE users SET sessions_ended_at = now() WHERE id = current_user_id();
