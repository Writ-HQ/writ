-- RecentlyAsked reports whether this address asked through this form in
-- the last day and has not confirmed.
-- name: RecentlyAsked :one
SELECT EXISTS (
	SELECT 1 FROM signup_submissions
	WHERE form_id = sqlc.arg(form_id) AND status = 'pending' AND lower(email) = lower(sqlc.arg(email)::text)
		AND created_at > now() - interval '1 day'
);

-- name: CreateSubmission :one
INSERT INTO signup_submissions (tenant_id, form_id, language, first_name, last_name, email, phone, expires_at)
VALUES (current_tenant_id(), sqlc.arg(form_id), sqlc.arg(language), sqlc.arg(first_name), sqlc.arg(last_name),
	sqlc.arg(email), sqlc.narg(phone), now() + interval '7 days')
RETURNING *;

-- name: GetSubmissionForUpdate :one
SELECT * FROM signup_submissions WHERE id = $1 FOR UPDATE;

-- SetToken gives a pending request its link's token, made each time the
-- link is sent.
-- name: SetToken :execrows
UPDATE signup_submissions SET token_hash = sqlc.arg(token_hash)
WHERE id = sqlc.arg(id) AND status = 'pending' AND link_sent_at IS NULL AND expires_at > now();

-- name: MarkLinkSent :exec
UPDATE signup_submissions SET link_sent_at = now() WHERE id = $1 AND status = 'pending';

-- name: Confirm :exec
UPDATE signup_submissions SET status = 'confirmed', person_id = sqlc.arg(person_id), confirmed_at = now(),
	first_name = NULL, last_name = NULL, email = NULL, phone = NULL
WHERE id = sqlc.arg(id) AND status = 'pending';

-- FindSubmission finds the request a confirmation token was made for, in
-- any tenant (migration 00025). It runs with no tenant set.
-- name: FindSubmission :one
SELECT f.tenant_id::uuid AS tenant_id, f.submission_id::uuid AS submission_id
FROM find_signup(sqlc.arg(token_hash)::bytea) AS f;
