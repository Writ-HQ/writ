-- The cases module's tables are under row-level security with the
-- tenant's own rows only (migration 00016). Every query here runs inside
-- database.WithTenant, so queries do not filter by tenant_id themselves,
-- and inserts take the tenant from current_tenant_id().

-- NextCaseNumber takes the tenant's next case number, locking its counter
-- until the transaction ends.
-- name: NextCaseNumber :one
INSERT INTO case_counters (tenant_id, last_number) VALUES (current_tenant_id(), 1)
ON CONFLICT (tenant_id) DO UPDATE SET last_number = case_counters.last_number + 1
RETURNING last_number;

-- name: CreateCase :one
INSERT INTO cases (
	tenant_id, number, person_id, topic_id, summary, status, assignee_id, due_on,
	agency, agency_contact, agency_reference, consent_to_act, consent_to_act_on, created_by
) VALUES (
	current_tenant_id(), sqlc.arg(number), sqlc.arg(person_id), sqlc.narg(topic_id), sqlc.arg(summary), 'open',
	sqlc.narg(assignee_id), sqlc.narg(due_on), sqlc.narg(agency), sqlc.narg(agency_contact), sqlc.narg(agency_reference),
	sqlc.arg(consent_to_act), sqlc.narg(consent_to_act_on), sqlc.narg(created_by)
)
RETURNING *;

-- name: GetCase :one
SELECT * FROM cases WHERE id = $1 AND deleted_at IS NULL;

-- GetCaseForUpdate locks a case for a change. Every change to a case and
-- every note starts here, so they happen one at a time.
-- name: GetCaseForUpdate :one
SELECT * FROM cases WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: GetDeletedCaseForUpdate :one
SELECT * FROM cases WHERE id = $1 AND deleted_at IS NOT NULL FOR UPDATE;

-- name: UpdateCase :one
UPDATE cases SET
	topic_id = sqlc.narg(topic_id), summary = sqlc.arg(summary), status = sqlc.arg(status),
	assignee_id = sqlc.narg(assignee_id), due_on = sqlc.narg(due_on), agency = sqlc.narg(agency),
	agency_contact = sqlc.narg(agency_contact), agency_reference = sqlc.narg(agency_reference),
	consent_to_act = sqlc.arg(consent_to_act), consent_to_act_on = sqlc.narg(consent_to_act_on),
	closed_at = sqlc.narg(closed_at), last_activity_at = now()
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: TouchCase :exec
UPDATE cases SET last_activity_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: DeleteCase :execrows
UPDATE cases SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: RestoreCase :one
UPDATE cases SET deleted_at = NULL WHERE id = $1 AND deleted_at IS NOT NULL
RETURNING *;

-- ListCases returns one page of the tenant's cases, newest first, after
-- the case whose id is the cursor. A case needs attention when it is not
-- closed and is past its due date (before today, the date on the
-- tenant's clock), or nothing has happened on it for quiet_days.
-- name: ListCases :many
SELECT * FROM cases c
WHERE c.deleted_at IS NULL
  AND (sqlc.narg(status)::text IS NULL OR c.status = sqlc.narg(status)::text)
  AND (sqlc.narg(closed)::boolean IS NULL OR (c.status = 'closed') = sqlc.narg(closed)::boolean)
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR c.assignee_id = sqlc.narg(assignee_id)::uuid)
  AND (NOT sqlc.arg(unassigned)::boolean OR c.assignee_id IS NULL)
  AND (sqlc.narg(person_id)::uuid IS NULL OR c.person_id = sqlc.narg(person_id)::uuid)
  AND (sqlc.narg(topic_id)::uuid IS NULL OR c.topic_id = sqlc.narg(topic_id)::uuid)
  AND (NOT sqlc.arg(needs_attention)::boolean OR (
	c.status <> 'closed' AND (
		c.due_on < sqlc.arg(today)::date
		OR c.last_activity_at < now() - make_interval(days => sqlc.arg(quiet_days)::int)
	)
  ))
  -- What Find adds (decision 0102); each is ignored when NULL.
  AND (sqlc.narg(number)::bigint IS NULL OR c.number = sqlc.narg(number)::bigint)
  AND (sqlc.narg(person_ids)::uuid[] IS NULL OR c.person_id = ANY(sqlc.narg(person_ids)::uuid[]))
  AND (sqlc.narg(overdue_on)::date IS NULL OR (c.status <> 'closed' AND c.due_on < sqlc.narg(overdue_on)::date))
  AND (sqlc.narg(opened_from)::timestamptz IS NULL OR c.created_at >= sqlc.narg(opened_from)::timestamptz)
  AND (sqlc.narg(opened_before)::timestamptz IS NULL OR c.created_at < sqlc.narg(opened_before)::timestamptz)
  AND (sqlc.narg(closed_from)::timestamptz IS NULL OR c.closed_at >= sqlc.narg(closed_from)::timestamptz)
  AND (sqlc.narg(closed_before)::timestamptz IS NULL OR c.closed_at < sqlc.narg(closed_before)::timestamptz)
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR c.id < sqlc.arg(after)::uuid)
ORDER BY c.id DESC
LIMIT sqlc.arg(page_size);

-- CountCasesNeedingAttention counts the cases that are not closed and are
-- past their due date (before today, on the tenant's clock: overdue), or
-- are not overdue but have had nothing
-- happen for quiet_days (quiet), and the open cases with nobody assigned.
-- With an assignee, only their cases are counted, and unassigned is 0.
-- name: CountCasesNeedingAttention :one
SELECT
	count(*) FILTER (WHERE due_on < sqlc.arg(today)::date) AS overdue,
	count(*) FILTER (WHERE (due_on IS NULL OR due_on >= sqlc.arg(today)::date)
		AND last_activity_at < now() - make_interval(days => sqlc.arg(quiet_days)::int)) AS quiet,
	count(*) FILTER (WHERE assignee_id IS NULL) AS unassigned
FROM cases
WHERE deleted_at IS NULL AND status <> 'closed'
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR assignee_id = sqlc.narg(assignee_id)::uuid);

-- name: AddCaseNote :one
INSERT INTO case_notes (tenant_id, case_id, author_id, body)
VALUES (current_tenant_id(), sqlc.arg(case_id), sqlc.narg(author_id), sqlc.arg(body))
RETURNING *;

-- ListCaseNotes returns one page of a case's notes, oldest first.
-- name: ListCaseNotes :many
SELECT * FROM case_notes
WHERE case_id = sqlc.arg(case_id) AND id > sqlc.arg(after)::uuid
ORDER BY id
LIMIT sqlc.arg(page_size);

-- name: RecordCaseEvent :exec
INSERT INTO case_events (tenant_id, case_id, actor_id, action, changes)
VALUES (current_tenant_id(), sqlc.arg(case_id), sqlc.narg(actor_id), sqlc.arg(action), sqlc.arg(changes));

-- ListCaseEvents returns one page of a case's history, newest first.
-- name: ListCaseEvents :many
SELECT * FROM case_events
WHERE case_id = sqlc.arg(case_id)
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR id < sqlc.arg(after)::uuid)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- CountCaseActivity counts the cases opened and closed in this period
-- (from this_start to this_end) and the one before (from last_start to
-- this_start).
-- Deleted cases are left out.
-- name: CountCaseActivity :one
SELECT
	count(*) FILTER (WHERE created_at >= sqlc.arg(this_start)::timestamptz
		AND created_at < sqlc.arg(this_end)::timestamptz) AS opened_this,
	count(*) FILTER (WHERE created_at >= sqlc.arg(last_start)::timestamptz
		AND created_at < sqlc.arg(this_start)::timestamptz) AS opened_last,
	count(*) FILTER (WHERE closed_at >= sqlc.arg(this_start)::timestamptz
		AND closed_at < sqlc.arg(this_end)::timestamptz) AS closed_this,
	count(*) FILTER (WHERE closed_at >= sqlc.arg(last_start)::timestamptz
		AND closed_at < sqlc.arg(this_start)::timestamptz) AS closed_last
FROM cases
WHERE deleted_at IS NULL
  AND (created_at >= sqlc.arg(last_start)::timestamptz OR closed_at >= sqlc.arg(last_start)::timestamptz);

-- MovePersonCases moves every case of one person to another, deleted
-- cases included, when the two records are merged. It returns the cases
-- moved.
-- name: MovePersonCases :many
UPDATE cases SET person_id = sqlc.arg(to_person)::uuid
WHERE person_id = sqlc.arg(from_person)::uuid
RETURNING id;

-- ListQuietAssignedCases returns the cases that are not closed, have
-- someone assigned, and went quiet in the last week: nothing has happened
-- on them for quiet_days, but something did within quiet_days + 7. They
-- are for the reminder Writ sends (decision 0051), which is once for each
-- time a case goes quiet. The oldest quiet first.
-- name: ListQuietAssignedCases :many
SELECT id, number, assignee_id::uuid AS assignee_id, last_activity_at FROM cases
WHERE deleted_at IS NULL AND status <> 'closed' AND assignee_id IS NOT NULL
  AND last_activity_at < now() - make_interval(days => sqlc.arg(quiet_days)::int)
  AND last_activity_at >= now() - make_interval(days => sqlc.arg(quiet_days)::int + 7)
ORDER BY last_activity_at, id
LIMIT 1000;

-- name: PeopleWithLiveCases :many
-- The people with a case that is not closed, for the map (decision 0075).
SELECT DISTINCT c.person_id
FROM cases c
WHERE c.deleted_at IS NULL
  AND c.status <> 'closed'
  AND (sqlc.narg(status)::text IS NULL OR c.status = sqlc.narg(status)::text)
  AND (sqlc.narg(topic_id)::uuid IS NULL OR c.topic_id = sqlc.narg(topic_id)::uuid)
  AND (sqlc.narg(assignee_id)::uuid IS NULL OR c.assignee_id = sqlc.narg(assignee_id)::uuid)
ORDER BY c.person_id
LIMIT sqlc.arg(max_people);

-- CountCasesOpenNow counts the open cases, those waiting (on an agency or the
-- person) and those past their due date, for the weekly briefing.
-- name: CountCasesOpenNow :one
SELECT
	count(*) FILTER (WHERE status = 'waiting') AS waiting,
	count(*) FILTER (WHERE due_on < sqlc.arg(today)::date) AS overdue,
	count(*) AS open
FROM cases
WHERE deleted_at IS NULL AND status <> 'closed';

-- CountCasesOpenedByTopic counts the cases opened in a period, by topic
-- (null for none), most first.
-- name: CountCasesOpenedByTopic :many
SELECT t.name AS topic, count(*) AS cases
FROM cases c LEFT JOIN case_topics t ON t.id = c.topic_id
WHERE c.deleted_at IS NULL AND c.created_at >= sqlc.arg(period_start)::timestamptz
  AND c.created_at < sqlc.arg(period_end)::timestamptz
GROUP BY t.name
ORDER BY count(*) DESC, t.name
LIMIT 20;

-- CaseSummariesOpened and CaseSummariesClosed return the summaries of the
-- cases opened or closed in a period, newest first, with their topic.
-- name: CaseSummariesOpened :many
SELECT c.summary, t.name AS topic
FROM cases c LEFT JOIN case_topics t ON t.id = c.topic_id
WHERE c.deleted_at IS NULL AND c.created_at >= sqlc.arg(period_start)::timestamptz
  AND c.created_at < sqlc.arg(period_end)::timestamptz
ORDER BY c.id DESC
LIMIT sqlc.arg(page_size);

-- name: CaseSummariesClosed :many
SELECT c.summary, t.name AS topic
FROM cases c LEFT JOIN case_topics t ON t.id = c.topic_id
WHERE c.deleted_at IS NULL AND c.closed_at >= sqlc.arg(period_start)::timestamptz
  AND c.closed_at < sqlc.arg(period_end)::timestamptz
ORDER BY c.closed_at DESC
LIMIT sqlc.arg(page_size);
