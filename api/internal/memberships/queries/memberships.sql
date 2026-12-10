-- Queries of the person_memberships module (decision 0062). Every one runs inside
-- a tenant transaction: row-level security keeps it to the tenant.

-- name: ListTypes :many
-- Every type, or the one named; members counts the memberships of it that
-- hold today.
SELECT t.*, (
	SELECT count(*) FROM person_memberships m
	WHERE m.type_id = t.id AND m.deleted_at IS NULL AND m.cancelled_at IS NULL AND m.joined_on IS NOT NULL
		AND (m.ends_on IS NULL OR m.ends_on >= sqlc.arg(today)::date)
)::integer AS members
FROM membership_types t
WHERE sqlc.narg(id)::uuid IS NULL OR t.id = sqlc.narg(id)
ORDER BY (t.archived_at IS NOT NULL), t.id;

-- name: CountTypes :one
SELECT count(*) FROM membership_types;

-- name: CreateType :one
INSERT INTO membership_types (tenant_id, name_en, name_fr, term_months, price_cents, created_by)
VALUES (current_tenant_id(), sqlc.narg(name_en), sqlc.narg(name_fr), sqlc.narg(term_months), sqlc.narg(price_cents), sqlc.arg(created_by))
RETURNING *;

-- name: GetType :one
SELECT * FROM membership_types WHERE id = sqlc.arg(id);

-- name: GetTypeForUpdate :one
SELECT * FROM membership_types WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: UpdateType :one
UPDATE membership_types SET name_en = sqlc.narg(name_en), name_fr = sqlc.narg(name_fr), term_months = sqlc.narg(term_months),
	price_cents = sqlc.narg(price_cents),
	archived_at = CASE WHEN sqlc.arg(archived)::boolean THEN coalesce(archived_at, now()) ELSE NULL END
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: TypeHasMemberships :one
-- Deleted memberships count: their terms have the type's length.
SELECT EXISTS (SELECT 1 FROM person_memberships WHERE type_id = sqlc.arg(type_id));

-- name: TermsOfTypes :many
SELECT id, term_months FROM membership_types WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListMemberships :many
-- Newest first. status is worked out as StatusOn does in Go, on the day
-- given: ending is a last day ending_days away or less, never for a
-- one-month type.
SELECT m.* FROM person_memberships m JOIN membership_types t ON t.id = m.type_id
WHERE m.deleted_at IS NULL
	AND (sqlc.narg(type_id)::uuid IS NULL OR m.type_id = sqlc.narg(type_id))
	AND (sqlc.narg(person_id)::uuid IS NULL OR m.person_id = sqlc.narg(person_id))
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000' OR m.id < sqlc.arg(after))
	AND (sqlc.narg(status)::text IS NULL OR sqlc.narg(status) = CASE
		WHEN m.cancelled_at IS NOT NULL THEN 'cancelled'
		WHEN m.joined_on IS NULL THEN 'pending'
		WHEN m.ends_on IS NULL THEN 'active'
		WHEN m.ends_on < sqlc.arg(today)::date THEN 'lapsed'
		WHEN t.term_months IS DISTINCT FROM 1 AND m.ends_on <= sqlc.arg(today)::date + sqlc.arg(ending_days)::integer THEN 'ending'
		ELSE 'active' END)
ORDER BY m.id DESC
LIMIT sqlc.arg(page_size);

-- name: MembershipExists :one
SELECT EXISTS (SELECT 1 FROM person_memberships WHERE id = sqlc.arg(id));

-- name: GetMembership :one
SELECT * FROM person_memberships WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: GetMembershipForUpdate :one
SELECT * FROM person_memberships WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- name: GetAnyMembership :one
-- Deleted or not: for a payment asked for a membership deleted since.
SELECT * FROM person_memberships WHERE id = sqlc.arg(id);

-- name: LiveMembershipOfForUpdate :one
-- A person's live membership of a type, if they have one.
SELECT * FROM person_memberships
WHERE person_id = sqlc.arg(person_id) AND type_id = sqlc.arg(type_id) AND deleted_at IS NULL
FOR UPDATE;

-- name: CreateMembership :one
INSERT INTO person_memberships (tenant_id, person_id, type_id, joined_on, ends_on, created_by)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(type_id), sqlc.narg(joined_on), sqlc.narg(ends_on), sqlc.narg(created_by))
ON CONFLICT (tenant_id, person_id, type_id) WHERE deleted_at IS NULL DO NOTHING
RETURNING *;

-- name: SetMembershipDays :one
-- After a term is added: its days, and, if asked, no longer cancelled.
UPDATE person_memberships SET joined_on = sqlc.narg(joined_on), ends_on = sqlc.narg(ends_on),
	cancelled_at = CASE WHEN sqlc.arg(take_back)::boolean THEN NULL ELSE cancelled_at END,
	cancelled_by = CASE WHEN sqlc.arg(take_back)::boolean THEN NULL ELSE cancelled_by END
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: CancelMembership :one
UPDATE person_memberships SET cancelled_at = now(), cancelled_by = sqlc.arg(cancelled_by)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL AND cancelled_at IS NULL
RETURNING *;

-- name: RecordCancellation :exec
-- Kept for the person's timeline: a renewal takes back the cancellation
-- on person_memberships, never this.
INSERT INTO membership_cancellations (tenant_id, membership_id, cancelled_at, cancelled_by)
VALUES (current_tenant_id(), sqlc.arg(membership_id), sqlc.arg(cancelled_at), sqlc.narg(cancelled_by));

-- name: DeleteMembership :one
UPDATE person_memberships SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: AddTerm :one
-- A payment adds at most one term: a second try finds none.
INSERT INTO membership_terms (tenant_id, membership_id, starts_on, ends_on, paid_by, payment_id, amount_cents, note, recorded_by)
VALUES (current_tenant_id(), sqlc.arg(membership_id), sqlc.arg(starts_on), sqlc.narg(ends_on), sqlc.arg(paid_by),
	sqlc.narg(payment_id), sqlc.narg(amount_cents), sqlc.arg(note), sqlc.narg(recorded_by))
ON CONFLICT (tenant_id, payment_id) DO NOTHING
RETURNING *;

-- name: ListTerms :many
SELECT * FROM membership_terms WHERE membership_id = sqlc.arg(membership_id) ORDER BY starts_on DESC, id DESC;

-- name: MembershipsOfPersonForUpdate :many
SELECT * FROM person_memberships WHERE person_id = sqlc.arg(person_id) AND deleted_at IS NULL ORDER BY id FOR UPDATE;

-- name: MoveMembership :exec
UPDATE person_memberships SET person_id = sqlc.arg(person_id) WHERE id = sqlc.arg(id);

-- name: MoveDeletedMemberships :exec
UPDATE person_memberships SET person_id = sqlc.arg(to_person) WHERE person_id = sqlc.arg(from_person) AND deleted_at IS NOT NULL;

-- name: MoveTerms :exec
UPDATE membership_terms SET membership_id = sqlc.arg(to_membership) WHERE membership_id = sqlc.arg(from_membership);

-- name: MoveCancellations :exec
UPDATE membership_cancellations SET membership_id = sqlc.arg(to_membership) WHERE membership_id = sqlc.arg(from_membership);

-- name: SetMergedMembership :exec
-- The membership kept when two people with one of the same type are merged.
UPDATE person_memberships SET joined_on = sqlc.narg(joined_on), ends_on = sqlc.narg(ends_on), cancelled_at = sqlc.narg(cancelled_at),
	cancelled_by = sqlc.narg(cancelled_by)
WHERE id = sqlc.arg(id);

-- name: EndingOn :many
-- Live memberships, not cancelled, whose last day is one of the days, with
-- their type's names. One-month types are left out: a monthly payment
-- renews them.
SELECT m.id, m.person_id, m.ends_on, t.name_en, t.name_fr
FROM person_memberships m JOIN membership_types t ON t.id = m.type_id
WHERE m.deleted_at IS NULL AND m.cancelled_at IS NULL AND m.ends_on = ANY(sqlc.arg(days)::date[])
	AND t.term_months IS DISTINCT FROM 1
ORDER BY m.id;

-- name: CountEndingAndLapsed :one
-- As ListMemberships words status: ending is a last day ending_days away
-- or less (never for a one-month type), and lapsed counts those whose
-- last day was in the past ending_days.
SELECT
	count(*) FILTER (WHERE m.ends_on >= sqlc.arg(today)::date AND m.ends_on <= sqlc.arg(today)::date + sqlc.arg(ending_days)::integer
		AND t.term_months IS DISTINCT FROM 1)::bigint AS ending,
	count(*) FILTER (WHERE m.ends_on < sqlc.arg(today)::date AND m.ends_on >= sqlc.arg(today)::date - sqlc.arg(ending_days)::integer)::bigint AS lapsed
FROM person_memberships m JOIN membership_types t ON t.id = m.type_id
WHERE m.deleted_at IS NULL AND m.cancelled_at IS NULL;
