-- A person's skills and availability.

-- name: GetProfile :one
SELECT * FROM volunteer_profiles WHERE person_id = sqlc.arg(person_id);

-- name: SetProfile :one
INSERT INTO volunteer_profiles (tenant_id, person_id, skill_ids, availability, updated_by)
VALUES (current_tenant_id(), sqlc.arg(person_id), sqlc.arg(skill_ids)::uuid[], sqlc.arg(availability)::text[], sqlc.narg(updated_by))
ON CONFLICT (tenant_id, person_id) DO UPDATE
SET skill_ids = EXCLUDED.skill_ids, availability = EXCLUDED.availability, updated_by = EXCLUDED.updated_by
RETURNING *;
