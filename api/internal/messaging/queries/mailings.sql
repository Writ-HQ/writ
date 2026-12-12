-- name: CreateMailing :one
INSERT INTO mailings (tenant_id, name, subject_en, body_en, subject_fr, body_fr, list_id, require_opt_in, created_by,
	test_subject_en, test_subject_fr, test_share, test_wait_hours)
VALUES (current_tenant_id(), sqlc.arg(name), sqlc.narg(subject_en), sqlc.narg(body_en), sqlc.narg(subject_fr),
	sqlc.narg(body_fr), sqlc.narg(list_id), sqlc.arg(require_opt_in), sqlc.arg(created_by),
	sqlc.narg(test_subject_en), sqlc.narg(test_subject_fr), sqlc.narg(test_share), sqlc.narg(test_wait_hours))
RETURNING *;

-- name: GetMailing :one
SELECT * FROM mailings WHERE id = $1 AND deleted_at IS NULL;

-- name: GetMailingForUpdate :one
SELECT * FROM mailings WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- ListMailings returns one page of the tenant's mailings, newest first.
-- name: ListMailings :many
SELECT * FROM mailings
WHERE deleted_at IS NULL
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id < sqlc.arg(after)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- HasSentMailing says whether the tenant has sent, or is sending, a
-- mailing (Today's checklist, decision 0053).
-- name: HasSentMailing :one
SELECT EXISTS (SELECT 1 FROM mailings WHERE deleted_at IS NULL AND status IN ('testing', 'sending', 'sent'));

-- name: UpdateDraft :one
UPDATE mailings SET name = sqlc.arg(name), subject_en = sqlc.narg(subject_en), body_en = sqlc.narg(body_en),
	subject_fr = sqlc.narg(subject_fr), body_fr = sqlc.narg(body_fr), list_id = sqlc.narg(list_id),
	require_opt_in = sqlc.arg(require_opt_in), picture_alt_en = sqlc.arg(picture_alt_en), picture_alt_fr = sqlc.arg(picture_alt_fr),
	test_subject_en = sqlc.narg(test_subject_en), test_subject_fr = sqlc.narg(test_subject_fr),
	test_share = sqlc.narg(test_share), test_wait_hours = sqlc.narg(test_wait_hours),
	status = 'draft', scheduled_at = NULL, scheduled_by = NULL, schedule_failure = NULL, review_refusal = NULL
WHERE id = sqlc.arg(id) AND status IN ('draft', 'scheduled') AND deleted_at IS NULL
RETURNING *;

-- DeleteDraft deletes a draft, and forgets its picture, whose file the
-- caller then removes.
-- name: DeleteDraft :execrows
UPDATE mailings SET deleted_at = now(), status = 'draft', scheduled_at = NULL, scheduled_by = NULL,
	picture_id = NULL, picture_key = NULL, picture_width = NULL, picture_height = NULL
WHERE id = $1 AND status IN ('draft', 'scheduled') AND deleted_at IS NULL;

-- StartSending marks a mailing 'sending', or 'testing' until test_ends_at
-- when it has a subject test (decision 0061).
-- name: StartSending :one
UPDATE mailings SET status = sqlc.arg(status), sent_by = sqlc.arg(sent_by), started_at = now(),
	recipient_count = sqlc.arg(recipient_count), schedule_failure = NULL, review_refusal = NULL, test_ends_at = sqlc.narg(test_ends_at)
WHERE id = sqlc.arg(id) AND status IN ('draft', 'scheduled') AND deleted_at IS NULL
RETURNING *;

-- name: FinishSending :execrows
UPDATE mailings SET status = 'sent', finished_at = now(), held_until = NULL WHERE id = $1 AND status = 'sending';

-- name: CancelSending :one
UPDATE mailings SET status = 'cancelled', finished_at = now(), held_until = NULL WHERE id = $1 AND status IN ('testing', 'sending')
RETURNING *;

-- MailingStats counts what happened to each mailing's recipients.
-- name: MailingStats :many
SELECT mailing_id,
	count(*) FILTER (WHERE status IN ('queued', 'held', 'sending'))::integer AS waiting,
	count(*) FILTER (WHERE status = 'sent')::integer AS sent,
	count(*) FILTER (WHERE status = 'failed')::integer AS failed,
	count(*) FILTER (WHERE status = 'cancelled')::integer AS cancelled,
	count(delivered_at)::integer AS delivered,
	count(bounced_at)::integer AS bounced,
	count(complained_at)::integer AS complained,
	count(opened_at)::integer AS opened,
	count(clicked_at)::integer AS clicked,
	count(unsubscribed_at)::integer AS unsubscribed
FROM mailing_recipients
WHERE mailing_id = ANY(sqlc.arg(mailing_ids)::uuid[])
GROUP BY mailing_id;

-- VariantStats counts the same for each group of the mailings' subject
-- tests (decision 0061).
-- name: VariantStats :many
SELECT mailing_id, variant::text AS variant,
	count(*) FILTER (WHERE status IN ('queued', 'sending'))::integer AS waiting,
	count(*) FILTER (WHERE status = 'sent')::integer AS sent,
	count(*) FILTER (WHERE status = 'failed')::integer AS failed,
	count(*) FILTER (WHERE status = 'cancelled')::integer AS cancelled,
	count(delivered_at)::integer AS delivered,
	count(bounced_at)::integer AS bounced,
	count(complained_at)::integer AS complained,
	count(opened_at)::integer AS opened,
	count(clicked_at)::integer AS clicked,
	count(unsubscribed_at)::integer AS unsubscribed
FROM mailing_recipients
WHERE mailing_id = ANY(sqlc.arg(mailing_ids)::uuid[]) AND variant IS NOT NULL
GROUP BY mailing_id, variant;

-- ChooseWinner ends a mailing's subject test: the rest get the winner, and
-- it is sending again. chosen_by is NULL unless a person chose.
-- name: ChooseWinner :one
UPDATE mailings SET status = 'sending', winner = sqlc.arg(winner), winner_how = sqlc.arg(how),
	winner_chosen_by = sqlc.narg(chosen_by), winner_chosen_at = now()
WHERE id = sqlc.arg(id) AND status = 'testing' AND winner IS NULL
RETURNING *;

-- SetMailingPicture gives a draft its picture, or with NULLs takes it
-- away (decision 0052). The descriptions stay for the next picture.
-- name: SetMailingPicture :one
UPDATE mailings SET picture_id = sqlc.narg(picture_id), picture_key = sqlc.narg(picture_key),
	picture_width = sqlc.narg(picture_width), picture_height = sqlc.narg(picture_height)
WHERE id = sqlc.arg(id) AND status = 'draft' AND deleted_at IS NULL
RETURNING *;

-- Scheduling (decision 0058).

-- name: ScheduleMailing :one
UPDATE mailings SET status = 'scheduled', scheduled_at = sqlc.arg(scheduled_at), scheduled_by = sqlc.arg(scheduled_by),
	schedule_failure = NULL
WHERE id = sqlc.arg(id) AND status IN ('draft', 'scheduled') AND deleted_at IS NULL
RETURNING *;

-- UnscheduleMailing returns a scheduled mailing to draft; failure says
-- why when the job could not send it, and is NULL when someone chose to.
-- name: UnscheduleMailing :one
UPDATE mailings SET status = 'draft', scheduled_at = NULL, scheduled_by = NULL,
	schedule_failure = sqlc.narg(failure)
WHERE id = sqlc.arg(id) AND status = 'scheduled' AND deleted_at IS NULL
RETURNING *;

-- Review and the daily limit during a trial (decision 0067).

-- WithdrawReview returns a mailing waiting for review to draft.
-- name: WithdrawReview :one
UPDATE mailings SET status = 'draft', review_requested_at = NULL, review_requested_by = NULL
WHERE id = sqlc.arg(id) AND status = 'in_review' AND deleted_at IS NULL
RETURNING *;

-- HoldForReview makes a draft or scheduled mailing wait for review, with
-- the size its audience had.
-- name: HoldForReview :one
UPDATE mailings SET status = 'in_review', review_requested_at = now(), review_requested_by = sqlc.arg(requested_by),
	recipient_count = sqlc.arg(recipient_count), scheduled_at = NULL, scheduled_by = NULL, schedule_failure = NULL,
	review_refusal = NULL
WHERE id = sqlc.arg(id) AND status IN ('draft', 'scheduled') AND deleted_at IS NULL
RETURNING *;

-- SentSince counts what the tenant's mailings sent since a time, and what
-- is being sent now.
-- name: SentSince :one
SELECT count(*)::integer FROM mailing_recipients
WHERE tenant_id = current_tenant_id() AND ((status = 'sent' AND sent_at >= sqlc.arg(since)::timestamptz) OR status = 'sending');

-- name: SetHeldUntil :exec
UPDATE mailings SET held_until = sqlc.narg(held_until) WHERE id = sqlc.arg(id) AND held_until IS DISTINCT FROM sqlc.narg(held_until);

-- name: MailingsInReview :many
SELECT tenant_id::uuid AS tenant_id, tenant_name::text AS tenant_name, tenant_kind::text AS tenant_kind,
	mailing_id::uuid AS mailing_id, from_name::text AS from_name, reply_to::text AS reply_to,
	coalesce(subject_en, '')::text AS subject_en, coalesce(body_en, '')::text AS body_en,
	coalesce(subject_fr, '')::text AS subject_fr, coalesce(body_fr, '')::text AS body_fr,
	recipient_count::integer AS recipient_count, requested_at::timestamptz AS requested_at
FROM mailings_in_review();

-- ReviewMailing runs inside database.WithUser as a platform administrator;
-- the function checks that and records the decision (migration 00075).
-- name: ReviewMailing :many
-- scheduled_at is only meaningful when approving.
SELECT requested_by::uuid AS requested_by, coalesce(scheduled_at, now())::timestamptz AS scheduled_at
FROM review_mailing(sqlc.arg(tenant_id)::uuid, sqlc.arg(mailing_id)::uuid, sqlc.arg(approve)::boolean, sqlc.arg(note)::text);

-- CountMailingsInReview runs inside database.WithUser as a platform
-- administrator, for the admin panel's overview (decision 0076).
-- name: CountMailingsInReview :one
SELECT count(*)::bigint FROM mailings_in_review();

-- PlatformMailingsSent runs inside database.WithUser as a platform
-- administrator, for the admin panel (decision 0077).
-- name: PlatformMailingsSent :one
SELECT mailings::bigint AS mailings, recipients::bigint AS recipients
FROM platform_mailings_sent(sqlc.arg(tenant_id)::uuid, sqlc.arg(since)::timestamptz);

-- PlatformEmailHealth runs inside database.WithUser as a platform
-- administrator, for the admin panel's system health (decision 0079).
-- name: PlatformEmailHealth :many
SELECT tenant_id::uuid AS tenant_id, tenant_name::text AS tenant_name,
	sent_month::bigint AS sent_month, bounced_month::bigint AS bounced_month, complained_month::bigint AS complained_month,
	sent_week::bigint AS sent_week, bounced_week::bigint AS bounced_week, complained_week::bigint AS complained_week
FROM platform_email_health(sqlc.arg(month)::timestamptz, sqlc.arg(week)::timestamptz);
