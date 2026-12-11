-- name: NameSignUp :exec
-- Row-level security shows this transaction the sign-up with this id only.
SELECT set_config('app.sign_up_id', sqlc.arg(id)::text, true);

-- name: InsertSignUp :exec
INSERT INTO sign_ups (id, sealed, expires_at)
VALUES (sqlc.arg(id), sqlc.arg(sealed), sqlc.arg(expires_at));

-- name: GetSignUp :one
SELECT * FROM sign_ups
WHERE id = sqlc.arg(id) AND sealed IS NOT NULL AND expires_at > sqlc.arg(now);

-- name: CountSignUpTry :one
-- One more try at the code, if any are left.
UPDATE sign_ups SET tries = tries + 1, updated_at = now()
WHERE id = sqlc.arg(id) AND sealed IS NOT NULL AND expires_at > sqlc.arg(now)
  AND verified_at IS NULL AND tries < 5
RETURNING *;

-- name: VerifySignUp :exec
UPDATE sign_ups SET verified_at = now(), updated_at = now() WHERE id = sqlc.arg(id);

-- name: FinishSignUp :exec
UPDATE sign_ups SET sealed = NULL, updated_at = now() WHERE id = sqlc.arg(id);

-- name: PurgeSignUps :execrows
-- The purge tool's (decision 0021), as writ_owner inside database.WithPurge.
DELETE FROM sign_ups WHERE expires_at < sqlc.arg(before);
