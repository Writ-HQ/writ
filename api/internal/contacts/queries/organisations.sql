-- Organisations, who is linked to them, and relationships between people
-- (migration 00047). See people.sql for how these queries are scoped to
-- the tenant.

-- ListOrganisations returns one page of the tenant's organisations in
-- name order, after the one whose id is the cursor. pattern, when set, is
-- a lowercase LIKE pattern for the name, with wildcards escaped.
-- name: ListOrganisations :many
SELECT * FROM organisations o
WHERE o.deleted_at IS NULL
  AND (sqlc.narg(pattern)::text IS NULL OR lower(o.name) LIKE sqlc.narg(pattern)::text)
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
	OR (lower(o.name), o.id) > (SELECT lower(a.name), a.id FROM organisations a WHERE a.id = sqlc.arg(after)::uuid))
ORDER BY lower(o.name), o.id
LIMIT sqlc.arg(page_size);

-- name: CreateOrganisation :one
INSERT INTO organisations (tenant_id, name, email, phone, website, notes)
VALUES (current_tenant_id(), sqlc.arg(name), sqlc.narg(email), sqlc.narg(phone), sqlc.narg(website), sqlc.arg(notes))
RETURNING *;

-- name: GetOrganisation :one
SELECT * FROM organisations WHERE id = $1 AND deleted_at IS NULL;

-- name: GetOrganisationForUpdate :one
SELECT * FROM organisations WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: UpdateOrganisation :one
UPDATE organisations
SET name = sqlc.arg(name), email = sqlc.narg(email), phone = sqlc.narg(phone),
	website = sqlc.narg(website), notes = sqlc.arg(notes)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteOrganisation :execrows
UPDATE organisations SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- UnlinkEveryoneFrom unlinks everyone from a deleted organisation and
-- returns how many links that was.
-- name: UnlinkEveryoneFrom :execrows
UPDATE person_organisations SET deleted_at = now() WHERE organisation_id = $1 AND deleted_at IS NULL;

-- ListOrganisationMembers returns one page of the live people linked to
-- an organisation, in the people list's order, after the link whose id is
-- the cursor.
-- name: ListOrganisationMembers :many
SELECT l.id, l.person_id, l.role, p.first_name, p.last_name
FROM person_organisations l
JOIN people p ON p.id = l.person_id AND p.deleted_at IS NULL
WHERE l.organisation_id = sqlc.arg(organisation_id) AND l.deleted_at IS NULL
  AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
	OR ((p.last_name = ''), lower(p.last_name), lower(p.first_name), l.id) > (
		SELECT (ap.last_name = ''), lower(ap.last_name), lower(ap.first_name), al.id
		FROM person_organisations al JOIN people ap ON ap.id = al.person_id
		WHERE al.id = sqlc.arg(after)::uuid
	))
ORDER BY (p.last_name = ''), lower(p.last_name), lower(p.first_name), l.id
LIMIT sqlc.arg(page_size);

-- ListOrganisationsOf returns each person's live links to live
-- organisations, in organisation name order.
-- name: ListOrganisationsOf :many
SELECT l.id, l.person_id, l.organisation_id, l.role, o.name
FROM person_organisations l
JOIN organisations o ON o.id = l.organisation_id AND o.deleted_at IS NULL
WHERE l.person_id = ANY(sqlc.arg(person_ids)::uuid[]) AND l.deleted_at IS NULL
ORDER BY l.person_id, lower(o.name), l.id;

-- name: LinkPersonToOrganisation :one
INSERT INTO person_organisations (tenant_id, person_id, organisation_id, role)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(organisation_id), sqlc.arg(role))
RETURNING *;

-- name: SetLinkRole :one
UPDATE person_organisations SET role = sqlc.arg(role)
WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id) AND deleted_at IS NULL
RETURNING *;

-- name: UnlinkPerson :execrows
UPDATE person_organisations SET deleted_at = now()
WHERE id = sqlc.arg(id) AND person_id = sqlc.arg(person_id) AND deleted_at IS NULL;

-- MoveOrganisationLinks gives the kept person the duplicate's links to
-- organisations the kept person is not linked to. For merging; then
-- EndOrganisationLinksOf ends the duplicate's others.
-- name: MoveOrganisationLinks :exec
UPDATE person_organisations d SET person_id = sqlc.arg(into_person)::uuid
WHERE d.person_id = sqlc.arg(from_person)::uuid AND d.deleted_at IS NULL
  AND NOT EXISTS (
	SELECT 1 FROM person_organisations k
	WHERE k.person_id = sqlc.arg(into_person)::uuid AND k.organisation_id = d.organisation_id AND k.deleted_at IS NULL
  );

-- name: EndOrganisationLinksOf :exec
UPDATE person_organisations SET deleted_at = now() WHERE person_id = $1 AND deleted_at IS NULL;

-- ListRelationshipsOf returns the live relationships a person is in, with
-- the other person, who must be live too.
-- name: ListRelationshipsOf :many
SELECT r.id, r.person_id, r.other_id, r.kind, o.id AS with_id, o.first_name, o.last_name
FROM person_relationships r
JOIN people o ON o.id = CASE WHEN r.person_id = sqlc.arg(person_id)::uuid THEN r.other_id ELSE r.person_id END
	AND o.deleted_at IS NULL
WHERE (r.person_id = sqlc.arg(person_id)::uuid OR r.other_id = sqlc.arg(person_id)::uuid) AND r.deleted_at IS NULL
ORDER BY (o.last_name = ''), lower(o.last_name), lower(o.first_name), r.id;

-- name: AddRelationship :one
INSERT INTO person_relationships (tenant_id, person_id, other_id, kind)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(other_id), sqlc.arg(kind))
RETURNING *;

-- EndRelationship ends a relationship the person is in, either way round.
-- name: EndRelationship :execrows
UPDATE person_relationships SET deleted_at = now()
WHERE id = sqlc.arg(id) AND (person_id = sqlc.arg(person)::uuid OR other_id = sqlc.arg(person)::uuid)
  AND deleted_at IS NULL;

-- ListLiveRelationshipsInvolving returns every live relationship a person
-- is in, for merging.
-- name: ListLiveRelationshipsInvolving :many
SELECT * FROM person_relationships
WHERE (person_id = $1 OR other_id = $1) AND deleted_at IS NULL
ORDER BY id;

-- name: EndRelationshipByID :exec
UPDATE person_relationships SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- AddRelationshipIfMissing adds a relationship unless the same one is
-- already live. For merging.
-- name: AddRelationshipIfMissing :exec
INSERT INTO person_relationships (tenant_id, person_id, other_id, kind)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(other_id), sqlc.arg(kind))
ON CONFLICT DO NOTHING;
