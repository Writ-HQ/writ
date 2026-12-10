-- name: AddRecipients :execrows
INSERT INTO mailing_recipients (tenant_id, mailing_id, person_id, email, language)
SELECT current_tenant_id(), sqlc.arg(mailing_id)::uuid, unnest(sqlc.arg(person_ids)::uuid[]),
	unnest(sqlc.arg(emails)::text[]), unnest(sqlc.arg(languages)::text[]);

-- AssignTestGroups puts group_size random recipients of a mailing in
-- each of its subject test's groups, a and b, and holds the rest until a
-- winner is chosen (decision 0061).
-- name: AssignTestGroups :exec
WITH drawn AS (
	SELECT t.id, row_number() OVER (ORDER BY random()) AS n
	FROM mailing_recipients t WHERE t.mailing_id = sqlc.arg(mailing_id)::uuid
)
UPDATE mailing_recipients r SET
	variant = CASE WHEN d.n <= sqlc.arg(group_size)::integer THEN 'a'
		WHEN d.n <= 2 * sqlc.arg(group_size)::integer THEN 'b' END,
	status = CASE WHEN d.n <= 2 * sqlc.arg(group_size)::integer THEN 'queued' ELSE 'held' END
FROM drawn d
WHERE r.id = d.id;

-- ReleaseHeld queues the rest of a mailing once its test has a winner.
-- name: ReleaseHeld :execrows
UPDATE mailing_recipients SET status = 'queued' WHERE mailing_id = $1 AND status = 'held';

-- GiveUpGroups ends the sending of a mailing's test groups when their job
-- has given up (decision 0061): whoever was never tried is cancelled, as
-- when a mailing is stopped, and whoever was being sent may have been, so
-- is marked failed.
-- name: GiveUpGroups :execrows
UPDATE mailing_recipients SET status = CASE WHEN status = 'queued' THEN 'cancelled' ELSE 'failed' END
WHERE mailing_id = $1 AND variant IS NOT NULL AND status IN ('queued', 'sending');

-- TestGroupsBusy says whether some of a mailing's test groups are still
-- to be sent, or being sent.
-- name: TestGroupsBusy :one
SELECT EXISTS (
	SELECT 1 FROM mailing_recipients
	WHERE mailing_id = $1 AND variant IS NOT NULL AND status IN ('queued', 'sending'))::boolean AS busy;

-- NextQueued takes the next recipients to send to; with test_only, only
-- those in a subject test's groups. Another worker skips the ones taken.
-- name: NextQueued :many
SELECT id FROM mailing_recipients
WHERE mailing_id = sqlc.arg(mailing_id) AND status = 'queued'
	AND (NOT sqlc.arg(test_only)::boolean OR variant IS NOT NULL)
ORDER BY id
LIMIT sqlc.arg(batch)
FOR UPDATE SKIP LOCKED;

-- Claim marks recipients as being sent to, with each one's unsubscribe
-- token hash, and returns them.
-- name: Claim :many
UPDATE mailing_recipients r SET status = 'sending', unsubscribe_token_hash = c.hash
FROM (SELECT unnest(sqlc.arg(ids)::uuid[]) AS id, unnest(sqlc.arg(hashes)::bytea[]) AS hash) AS c
WHERE r.id = c.id AND r.status = 'queued'
RETURNING r.*;

-- name: MarkSent :exec
UPDATE mailing_recipients SET status = 'sent', provider_id = sqlc.arg(provider_id), sent_at = now()
WHERE id = sqlc.arg(id) AND status = 'sending';

-- name: MarkFailed :exec
UPDATE mailing_recipients SET status = 'failed' WHERE id = $1 AND status = 'sending';

-- FailUnfinished marks as failed the recipients a stopped worker left
-- being sent to: whether they got it is not known, and sending again
-- could send twice.
-- name: FailUnfinished :execrows
UPDATE mailing_recipients SET status = 'failed' WHERE mailing_id = $1 AND status = 'sending';

-- name: CancelQueued :execrows
UPDATE mailing_recipients SET status = 'cancelled' WHERE mailing_id = $1 AND status IN ('queued', 'held');

-- name: AnyQueued :one
SELECT EXISTS (SELECT 1 FROM mailing_recipients WHERE mailing_id = $1 AND status = 'queued')::boolean AS queued;

-- name: GetRecipient :one
SELECT * FROM mailing_recipients WHERE id = $1;

-- name: GetRecipientForUpdate :one
SELECT * FROM mailing_recipients WHERE id = $1 FOR UPDATE;

-- RecordEvent sets the time of the first event of a kind; later ones of
-- the same kind change nothing.
-- name: RecordEvent :one
UPDATE mailing_recipients SET
	delivered_at = CASE WHEN sqlc.arg(kind)::text = 'delivered' THEN coalesce(delivered_at, sqlc.arg(at)::timestamptz) ELSE delivered_at END,
	bounced_at = CASE WHEN sqlc.arg(kind)::text = 'bounced' THEN coalesce(bounced_at, sqlc.arg(at)::timestamptz) ELSE bounced_at END,
	complained_at = CASE WHEN sqlc.arg(kind)::text = 'complained' THEN coalesce(complained_at, sqlc.arg(at)::timestamptz) ELSE complained_at END,
	opened_at = CASE WHEN sqlc.arg(kind)::text = 'opened' THEN coalesce(opened_at, sqlc.arg(at)::timestamptz) ELSE opened_at END,
	clicked_at = CASE WHEN sqlc.arg(kind)::text = 'clicked' THEN coalesce(clicked_at, sqlc.arg(at)::timestamptz) ELSE clicked_at END,
	unsubscribed_at = CASE WHEN sqlc.arg(kind)::text = 'unsubscribed' THEN coalesce(unsubscribed_at, sqlc.arg(at)::timestamptz) ELSE unsubscribed_at END
WHERE id = sqlc.arg(id)
RETURNING *;

-- FindUnsubscribe finds the recipient an unsubscribe token was made for,
-- in any tenant (migration 00024). It runs with no tenant set.
-- name: FindUnsubscribe :one
SELECT f.tenant_id::uuid AS tenant_id, f.recipient_id::uuid AS recipient_id
FROM find_unsubscribe(sqlc.arg(token_hash)::bytea) AS f;

-- Requeue puts back a recipient whose message the provider did not take,
-- to be sent again later.
-- name: Requeue :exec
UPDATE mailing_recipients SET status = 'queued', unsubscribe_token_hash = NULL
WHERE id = $1 AND status = 'sending';

-- ListSentTo is one page of the mailings a person was sent or queued for,
-- newest first, for answering their request for access (decision 0042).
-- A mailing deleted since is still listed: they got it.
-- name: ListSentTo :many
SELECT r.id, r.mailing_id, m.name, m.subject_en, m.subject_fr,
	-- The subject they got, or will, is B in group b, or in the rest when
	-- B won (decision 0061).
	m.test_subject_en, m.test_subject_fr, r.variant, m.winner,
	r.email, r.language, r.status, r.sent_at,
	r.delivered_at, r.bounced_at, r.complained_at, r.opened_at, r.clicked_at, r.unsubscribed_at
FROM mailing_recipients r
JOIN mailings m ON m.tenant_id = r.tenant_id AND m.id = r.mailing_id
WHERE r.person_id = sqlc.arg(person_id)
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR r.id < sqlc.arg(after)::uuid)
ORDER BY r.id DESC
LIMIT sqlc.arg(page_size);
