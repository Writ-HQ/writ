-- Queries for the purge tool only (cmd/purge, docs/decisions/0021). They
-- run inside database.WithPurge, as writ_owner; anywhere else the
-- database refuses them or they find nothing.

-- ErasureSet is the person and everyone merged into them, at any depth:
-- erasing someone erases the duplicates they absorbed.
-- name: ErasureSet :many
WITH RECURSIVE chain (id) AS (
	SELECT p.id FROM people p
	WHERE p.tenant_id = current_tenant_id() AND p.id = sqlc.arg(person_id)
	UNION
	SELECT p.id FROM people p JOIN chain c ON p.merged_into = c.id
	WHERE p.tenant_id = current_tenant_id()
)
SELECT id FROM chain;

-- name: PeopleDeletedBefore :many
SELECT id FROM people
WHERE tenant_id = current_tenant_id() AND deleted_at < sqlc.arg(before)
ORDER BY id;

-- name: PurgeConsentOfPeople :execrows
DELETE FROM consent_events
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeFieldValuesOfPeople :execrows
DELETE FROM person_field_values
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeTagsOfPeople :execrows
DELETE FROM person_tags
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgeOrganisationLinksOfPeople :execrows
DELETE FROM person_organisations
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- PurgeRelationshipsOfPeople deletes every relationship the people are
-- in, whichever side they are on.
-- name: PurgeRelationshipsOfPeople :execrows
DELETE FROM person_relationships
WHERE tenant_id = current_tenant_id()
  AND (person_id = ANY(sqlc.arg(person_ids)::uuid[]) OR other_id = ANY(sqlc.arg(person_ids)::uuid[]));

-- name: PurgeEmailsOfPeople :execrows
DELETE FROM person_emails
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- name: PurgePhonesOfPeople :execrows
DELETE FROM person_phones
WHERE tenant_id = current_tenant_id() AND person_id = ANY(sqlc.arg(person_ids)::uuid[]);

-- PurgePeople deletes the people and returns their households.
-- name: PurgePeople :many
DELETE FROM people
WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(person_ids)::uuid[])
RETURNING household_id;

-- PurgeEmptyHouseholds deletes those of the households no one lives in
-- any more, deleted or not.
-- name: PurgeEmptyHouseholds :execrows
DELETE FROM households h
WHERE h.tenant_id = current_tenant_id() AND h.id = ANY(sqlc.arg(household_ids)::uuid[])
	AND NOT EXISTS (SELECT 1 FROM people p WHERE p.tenant_id = h.tenant_id AND p.household_id = h.id);

-- ErasedValuesOf returns every email address (in lower case) and phone
-- number the people have or had, deleted or not, for their fingerprints.
-- Only the purge tool runs this, while erasing.
-- name: ErasedValuesOf :many
SELECT 'email'::text AS kind, lower(email)::text AS value FROM person_emails WHERE person_id = ANY(sqlc.arg(ids)::uuid[])
UNION
SELECT 'phone'::text AS kind, number::text AS value FROM person_phones WHERE person_id = ANY(sqlc.arg(ids)::uuid[]);

-- AddErasedFingerprints keeps fingerprints, once each. Only the purge
-- tool runs this, as writ_owner, while erasing.
-- name: AddErasedFingerprints :execrows
INSERT INTO erased_fingerprints (tenant_id, kind, fingerprint)
SELECT current_tenant_id(), unnest(sqlc.arg(kinds)::text[]), unnest(sqlc.arg(fingerprints)::bytea[])
ON CONFLICT (tenant_id, kind, fingerprint) DO NOTHING;

-- MatchErasedFingerprints returns those of the fingerprints that are kept
-- for the tenant of the transaction.
-- name: MatchErasedFingerprints :many
SELECT kind, fingerprint FROM erased_fingerprints
WHERE tenant_id = current_tenant_id() AND fingerprint = ANY(sqlc.arg(fingerprints)::bytea[]);

-- PurgeLinksToOrganisationsDeletedBefore deletes every link to the
-- organisations deleted before the time.
-- name: PurgeLinksToOrganisationsDeletedBefore :execrows
DELETE FROM person_organisations l
USING organisations o
WHERE l.tenant_id = current_tenant_id() AND o.id = l.organisation_id AND o.deleted_at < sqlc.arg(before);

-- name: PurgeOrganisationsDeletedBefore :execrows
DELETE FROM organisations
WHERE tenant_id = current_tenant_id() AND deleted_at < sqlc.arg(before);
