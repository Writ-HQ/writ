-- +goose Up

-- Owned by the tasks module (decision 0055): the team's to-dos, about a
-- person or not, with whom they are for and when they are due.
--
-- Tenant-scoped, under forced row-level security; writ_app may not
-- DELETE: deleting a task sets deleted_at, and only the purge tool deletes
-- rows. Titles and notes may name people: never log them.
CREATE TABLE tasks (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	title       text NOT NULL CHECK (
		length(title) BETWEEN 1 AND 200 AND title = btrim(title) AND title !~ '[[:cntrl:]]'
	),
	notes       text NOT NULL DEFAULT '' CHECK (length(notes) <= 5000),
	-- Who it is about, if anyone.
	person_id   uuid,
	-- Whom it is for; NULL is no one yet, or someone who has left.
	assignee_id uuid REFERENCES users (id),
	-- A day on the tenant's clock.
	due_on      date,
	done_at     timestamptz,
	done_by     uuid REFERENCES users (id),
	created_by  uuid REFERENCES users (id),
	deleted_at  timestamptz,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT tasks_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT tasks_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT tasks_done_by_only_when_done CHECK (done_at IS NOT NULL OR done_by IS NULL),
	CONSTRAINT tasks_due_on_sensible CHECK (due_on BETWEEN date '2000-01-01' AND date '2999-12-31')
);

-- Open tasks, soonest due first (no date last); done tasks, latest first.
CREATE INDEX tasks_open ON tasks (tenant_id, (coalesce(due_on, 'infinity'::date)), id)
	WHERE deleted_at IS NULL AND done_at IS NULL;
CREATE INDEX tasks_open_by_assignee ON tasks (assignee_id, due_on)
	WHERE deleted_at IS NULL AND done_at IS NULL;
CREATE INDEX tasks_done ON tasks (tenant_id, done_at DESC, id DESC)
	WHERE deleted_at IS NULL AND done_at IS NOT NULL;
CREATE INDEX tasks_person ON tasks (person_id) WHERE person_id IS NOT NULL;
CREATE INDEX tasks_deleted ON tasks (deleted_at) WHERE deleted_at IS NOT NULL;

CREATE TRIGGER tasks_set_updated_at BEFORE UPDATE ON tasks
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE tasks FORCE ROW LEVEL SECURITY;

CREATE POLICY tasks_tenant_isolation ON tasks
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON tasks TO writ_app;

-- +goose Down
DROP TABLE tasks;
