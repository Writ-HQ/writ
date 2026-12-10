-- A person's timeline (decision 0054): the terms of their live memberships
-- (the first one started it, later ones renewed it) and their
-- cancellations, newest first, before (at, id) when before_at is given.
-- A term's id or, for a cancellation, the membership's id names the item.

-- name: ListTimelineMemberships :many
SELECT e.id, e.membership_id, e.type_id, e.name_en, e.name_fr, e.starts_on, e.ends_on, e.paid_by, e.actor_id, e.at, e.kind
FROM (
	-- Cancellations first: their nulls make the columns nullable.
	SELECT m.id, m.id AS membership_id, m.type_id, y.name_en, y.name_fr, NULL::date AS starts_on, NULL::date AS ends_on,
		NULL::text AS paid_by, m.cancelled_by AS actor_id, m.cancelled_at AS at, 'cancelled'::text AS kind
	FROM person_memberships m
	JOIN membership_types y ON y.tenant_id = m.tenant_id AND y.id = m.type_id
	WHERE m.person_id = sqlc.arg(person_id) AND m.deleted_at IS NULL AND m.cancelled_at IS NOT NULL
	UNION ALL
	SELECT t.id, m.id, m.type_id, y.name_en, y.name_fr, t.starts_on, t.ends_on, t.paid_by, t.recorded_by, t.created_at,
		(CASE WHEN EXISTS (
			SELECT 1 FROM membership_terms o
			WHERE o.membership_id = t.membership_id AND (o.starts_on, o.id) < (t.starts_on, t.id)
		) THEN 'renewed' ELSE 'started' END)::text
	FROM membership_terms t
	JOIN person_memberships m ON m.tenant_id = t.tenant_id AND m.id = t.membership_id
	JOIN membership_types y ON y.tenant_id = m.tenant_id AND y.id = m.type_id
	WHERE m.person_id = sqlc.arg(person_id) AND m.deleted_at IS NULL
) e
WHERE sqlc.narg(before_at)::timestamptz IS NULL OR (e.at, e.id) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_id)::uuid)
ORDER BY e.at DESC, e.id DESC
LIMIT sqlc.arg(page_size);

-- name: TimelineMembershipAt :one
-- When an item of the person's timeline happened: a term of one of their
-- live memberships, or a live membership's cancellation.
SELECT e.at::timestamptz FROM (
	SELECT t.created_at AS at
	FROM membership_terms t
	JOIN person_memberships m ON m.tenant_id = t.tenant_id AND m.id = t.membership_id
	WHERE t.id = sqlc.arg(id) AND m.person_id = sqlc.arg(person_id) AND m.deleted_at IS NULL
	UNION ALL
	SELECT m.cancelled_at
	FROM person_memberships m
	WHERE m.id = sqlc.arg(id) AND m.person_id = sqlc.arg(person_id) AND m.deleted_at IS NULL AND m.cancelled_at IS NOT NULL
) e
LIMIT 1;

-- name: ExportedMemberships :many
-- The live memberships of some people, for an export (decision 0020), by
-- person and then type.
SELECT m.person_id, m.type_id, y.name_en, y.name_fr, y.term_months, m.joined_on, m.ends_on, m.cancelled_at
FROM person_memberships m
JOIN membership_types y ON y.tenant_id = m.tenant_id AND y.id = m.type_id
WHERE m.person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND m.deleted_at IS NULL
ORDER BY m.person_id, coalesce(y.name_en, y.name_fr), y.id;
