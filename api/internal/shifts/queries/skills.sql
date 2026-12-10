-- The skills a workspace asks volunteers for (decision 0063).

-- name: ListSkills :many
SELECT * FROM volunteer_skills ORDER BY archived_at IS NOT NULL, coalesce(name_en, name_fr), id;

-- name: CountLiveSkills :one
SELECT count(*) FROM volunteer_skills WHERE archived_at IS NULL;

-- name: CreateSkill :one
INSERT INTO volunteer_skills (tenant_id, name_en, name_fr, created_by)
VALUES (current_tenant_id(), sqlc.narg(name_en), sqlc.narg(name_fr), sqlc.narg(created_by))
RETURNING *;

-- name: GetSkillForUpdate :one
SELECT * FROM volunteer_skills WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: UpdateSkill :one
UPDATE volunteer_skills SET name_en = sqlc.narg(name_en), name_fr = sqlc.narg(name_fr),
	archived_at = CASE WHEN sqlc.arg(archived)::boolean THEN coalesce(archived_at, now()) ELSE NULL END
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: LiveSkillsAmong :many
-- Which of the ids are skills of the workspace that are not archived.
SELECT id FROM volunteer_skills WHERE id = ANY(sqlc.arg(ids)::uuid[]) AND archived_at IS NULL;
