-- The breaches module's queries (decision 0070). Each runs inside
-- database.WithTenant, so row-level security keeps it to one tenant.

-- LockNumbers holds the tenant's breach numbers until the transaction
-- ends, so two reports at once do not take the same number.
-- name: LockNumbers :exec
SELECT pg_advisory_xact_lock(hashtextextended('breaches:' || current_tenant_id()::text, 0));

-- name: NextNumber :one
SELECT (coalesce(max(number), 0) + 1)::integer FROM breaches;

-- name: CreateBreach :one
INSERT INTO breaches (tenant_id, number, title, circumstances, occurred_from, occurred_to, discovered_on, reported_by)
VALUES (current_tenant_id(), sqlc.arg(number), sqlc.arg(title), sqlc.arg(circumstances), sqlc.narg(occurred_from),
	sqlc.narg(occurred_to), sqlc.arg(discovered_on), sqlc.arg(reported_by))
RETURNING *;

-- name: GetBreach :one
SELECT * FROM breaches WHERE id = sqlc.arg(id);

-- name: GetBreachForUpdate :one
SELECT * FROM breaches WHERE id = sqlc.arg(id) FOR UPDATE;

-- BreachExists says whether a cursor's breach is the tenant's.
-- name: BreachExists :one
SELECT EXISTS (SELECT 1 FROM breaches WHERE id = sqlc.arg(id));

-- name: UpdateBreach :one
UPDATE breaches SET
	title = sqlc.arg(title), circumstances = sqlc.arg(circumstances), occurred_from = sqlc.narg(occurred_from),
	occurred_to = sqlc.narg(occurred_to), discovered_on = sqlc.arg(discovered_on),
	information = sqlc.arg(information), information_notes = sqlc.arg(information_notes),
	people_count = sqlc.narg(people_count), people_count_exact = sqlc.arg(people_count_exact),
	export_id = sqlc.narg(export_id),
	encrypted = sqlc.narg(encrypted), recovered = sqlc.narg(recovered), malicious = sqlc.narg(malicious),
	sensitivity = sqlc.narg(sensitivity), misuse_likelihood = sqlc.narg(misuse_likelihood),
	real_risk = sqlc.narg(real_risk), assessment_notes = sqlc.arg(assessment_notes),
	assessed_by = sqlc.narg(assessed_by), assessed_at = sqlc.narg(assessed_at),
	steps_taken = sqlc.arg(steps_taken),
	commissioner = sqlc.narg(commissioner), commissioner_reported_on = sqlc.narg(commissioner_reported_on),
	people_notified_on = sqlc.narg(people_notified_on), notified_how = sqlc.arg(notified_how),
	contact_name = sqlc.arg(contact_name), contact_email = sqlc.arg(contact_email)
WHERE id = sqlc.arg(id) AND status = 'open'
RETURNING *;

-- name: SetStatus :one
UPDATE breaches SET status = sqlc.arg(status), closed_at = sqlc.narg(closed_at), closed_by = sqlc.narg(closed_by)
WHERE id = sqlc.arg(id)
RETURNING *;

-- ListBreaches is one page: open breaches first, then closed ones, the
-- latest first, after the cursor's breach.
-- name: ListBreaches :many
SELECT * FROM breaches
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
		OR (status = 'closed', -number) >
			(SELECT c.status = 'closed', -c.number FROM breaches c WHERE c.id = sqlc.arg(after)::uuid))
ORDER BY status = 'closed', number DESC
LIMIT sqlc.arg(page_size);

-- name: AddEvent :exec
INSERT INTO breach_events (tenant_id, breach_id, actor_id, action, parts)
VALUES (current_tenant_id(), sqlc.arg(breach_id), sqlc.narg(actor_id), sqlc.arg(action), sqlc.arg(parts));

-- name: ListEvents :many
SELECT * FROM breach_events WHERE breach_id = sqlc.arg(breach_id) ORDER BY id;
