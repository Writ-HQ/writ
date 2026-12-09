-- The tasks module's queries (decision 0055). Each runs inside
-- database.WithTenant, so row-level security keeps it to one tenant.

-- name: CreateTask :one
INSERT INTO tasks (tenant_id, title, notes, person_id, assignee_id, due_on, created_by)
VALUES (current_tenant_id(), sqlc.arg(title), sqlc.arg(notes), sqlc.narg(person_id), sqlc.narg(assignee_id),
	sqlc.narg(due_on), sqlc.arg(created_by))
RETURNING *;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- name: GetTaskForUpdate :one
SELECT * FROM tasks WHERE id = sqlc.arg(id) AND deleted_at IS NULL FOR UPDATE;

-- TaskExists says whether a cursor's task was ever the tenant's.
-- name: TaskExists :one
SELECT EXISTS (SELECT 1 FROM tasks WHERE id = sqlc.arg(id));

-- name: UpdateTask :one
UPDATE tasks SET title = sqlc.arg(title), notes = sqlc.arg(notes), person_id = sqlc.narg(person_id),
	assignee_id = sqlc.narg(assignee_id), due_on = sqlc.narg(due_on), done_at = sqlc.narg(done_at),
	done_by = sqlc.narg(done_by)
WHERE id = sqlc.arg(id) AND deleted_at IS NULL
RETURNING *;

-- name: DeleteTask :execrows
UPDATE tasks SET deleted_at = now() WHERE id = sqlc.arg(id) AND deleted_at IS NULL;

-- ListOpenTasks is one page of open tasks, soonest due first and those
-- with no day last, after the cursor's task. Each filter applies when
-- given.
-- name: ListOpenTasks :many
SELECT * FROM tasks
WHERE deleted_at IS NULL AND done_at IS NULL
	AND (NOT sqlc.arg(unassigned)::bool OR assignee_id IS NULL)
	AND (sqlc.narg(assignee_id)::uuid IS NULL OR assignee_id = sqlc.narg(assignee_id)::uuid)
	AND (sqlc.narg(person_id)::uuid IS NULL OR person_id = sqlc.narg(person_id)::uuid)
	AND (sqlc.narg(due_before)::date IS NULL OR due_on < sqlc.narg(due_before)::date)
	AND (sqlc.narg(due_on)::date IS NULL OR due_on = sqlc.narg(due_on)::date)
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
		OR (coalesce(due_on, 'infinity'::date), id) >
			(SELECT coalesce(c.due_on, 'infinity'::date), c.id FROM tasks c WHERE c.id = sqlc.arg(after)::uuid))
ORDER BY coalesce(due_on, 'infinity'::date), id
LIMIT sqlc.arg(page_size);

-- ListDoneTasks is one page of done tasks, latest done first, after the
-- cursor's task.
-- name: ListDoneTasks :many
SELECT * FROM tasks
WHERE deleted_at IS NULL AND done_at IS NOT NULL
	AND (NOT sqlc.arg(unassigned)::bool OR assignee_id IS NULL)
	AND (sqlc.narg(assignee_id)::uuid IS NULL OR assignee_id = sqlc.narg(assignee_id)::uuid)
	AND (sqlc.narg(person_id)::uuid IS NULL OR person_id = sqlc.narg(person_id)::uuid)
	AND (sqlc.arg(after)::uuid = '00000000-0000-0000-0000-000000000000'::uuid
		OR (done_at, id) < (SELECT c.done_at, c.id FROM tasks c WHERE c.id = sqlc.arg(after)::uuid))
ORDER BY done_at DESC, id DESC
LIMIT sqlc.arg(page_size);

-- CountDue counts a member's open tasks due before today and due today.
-- name: CountDue :one
SELECT count(*) FILTER (WHERE due_on < sqlc.arg(today)::date) AS overdue,
	count(*) FILTER (WHERE due_on = sqlc.arg(today)::date) AS due_today
FROM tasks
WHERE assignee_id = sqlc.arg(assignee_id) AND deleted_at IS NULL AND done_at IS NULL AND due_on <= sqlc.arg(today)::date;

-- UnassignUser takes a member who leaves off their open tasks.
-- name: UnassignUser :execrows
UPDATE tasks SET assignee_id = NULL
WHERE assignee_id = sqlc.arg(user_id) AND deleted_at IS NULL AND done_at IS NULL;

-- name: MovePersonTasks :execrows
UPDATE tasks SET person_id = sqlc.arg(to_person) WHERE person_id = sqlc.arg(from_person);
