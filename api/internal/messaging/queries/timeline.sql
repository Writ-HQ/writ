-- A person's timeline (decision 0054): the mailings they were sent, by
-- when, newest first, before (sent_at, id) when before_at is given. Those
-- queued or never sent are left out.

-- name: ListTimelineMailings :many
SELECT r.id, r.mailing_id, m.name, r.sent_at::timestamptz AS sent_at, r.delivered_at, r.bounced_at, r.complained_at,
	r.clicked_at, r.unsubscribed_at
FROM mailing_recipients r
JOIN mailings m ON m.tenant_id = r.tenant_id AND m.id = r.mailing_id
WHERE r.person_id = sqlc.arg(person_id) AND r.sent_at IS NOT NULL
	AND (sqlc.narg(before_at)::timestamptz IS NULL OR (r.sent_at, r.id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid))
ORDER BY r.sent_at DESC, r.id DESC
LIMIT sqlc.arg(page_size);

-- name: TimelineMailingAt :one
SELECT sent_at::timestamptz FROM mailing_recipients
WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id) AND sent_at IS NOT NULL;
