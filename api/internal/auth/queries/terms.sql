-- terms_acceptances is append-only and scoped to one user by row-level
-- security (decision 0074). Every query here runs inside database.WithUser.
-- There are no UPDATE or DELETE queries, and there must never be.

-- name: InsertTermsAcceptance :one
INSERT INTO terms_acceptances (user_id, version, accepted_at)
VALUES (current_user_id(), $1, $2)
RETURNING *;

-- name: ListTermsAcceptancesForCurrentUser :many
SELECT * FROM terms_acceptances
WHERE user_id = current_user_id()
ORDER BY accepted_at DESC, id DESC;
