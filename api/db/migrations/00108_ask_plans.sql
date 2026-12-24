-- +goose Up

-- Ask Writ's plans (decision 0103, owned by the assist module): work the
-- assistant prepared with an answer, one row an item. Nothing in a plan
-- is done until the member who asked approves it.
--
-- An item is as private as its conversation, goes with it when it is
-- purged, and may hold personal data: never log it. writ_app may not
-- DELETE.
ALTER TABLE ask_messages ADD CONSTRAINT ask_messages_owner_key UNIQUE (tenant_id, user_id, conversation_id, id);

CREATE TABLE ask_plan_items (
	id              uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id       uuid NOT NULL REFERENCES tenants (id),
	user_id         uuid NOT NULL REFERENCES users (id),
	conversation_id uuid NOT NULL,
	message_id      uuid NOT NULL,
	position        int NOT NULL CHECK (position BETWEEN 1 AND 25),
	kind            text NOT NULL CHECK (kind IN ('task', 'case_note', 'list')),
	-- A task's title, a note, or a list's name.
	text            text NOT NULL CHECK (length(text) BETWEEN 1 AND 10000),
	-- What it is about. Not foreign keys: the module that does the work
	-- checks them then.
	person_id       uuid,
	case_id         uuid,
	case_number     bigint,
	-- The person's name or the case's summary, when it was proposed.
	about           text NOT NULL DEFAULT '' CHECK (length(about) <= 1000),
	assignee_id     uuid,
	due_on          date,
	-- Who a list keeps (contacts.ListFilter), and how many that was.
	filter          jsonb CHECK (jsonb_typeof(filter) = 'object' AND octet_length(filter::text) <= 16384),
	matches         bigint CHECK (matches >= 0),
	status          text NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed', 'done', 'failed')),
	problem         text CHECK (problem IN ('gone', 'assignee', 'name_taken', 'bad_text')),
	-- The task, note or list it made.
	made_id         uuid,
	created_at      timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT ask_plan_items_message_fkey FOREIGN KEY (tenant_id, user_id, conversation_id, message_id)
		REFERENCES ask_messages (tenant_id, user_id, conversation_id, id) ON DELETE CASCADE,
	CONSTRAINT ask_plan_items_position_key UNIQUE (message_id, position),
	CONSTRAINT ask_plan_items_done CHECK ((status = 'done') = (made_id IS NOT NULL)),
	CONSTRAINT ask_plan_items_failed CHECK ((status = 'failed') = (problem IS NOT NULL)),
	CONSTRAINT ask_plan_items_kind CHECK (
		(kind = 'case_note') = (case_id IS NOT NULL) AND (case_id IS NULL) = (case_number IS NULL)
		AND (kind = 'list') = (filter IS NOT NULL) AND (filter IS NULL) = (matches IS NULL)
		AND (kind = 'task' OR (person_id IS NULL AND assignee_id IS NULL AND due_on IS NULL))
		AND (kind <> 'task' OR assignee_id IS NOT NULL))
);

CREATE INDEX ask_plan_items_conversation ON ask_plan_items (tenant_id, user_id, conversation_id, message_id, position);

CREATE TRIGGER ask_plan_items_set_updated_at BEFORE UPDATE ON ask_plan_items
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE ask_plan_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE ask_plan_items FORCE ROW LEVEL SECURITY;
CREATE POLICY ask_plan_items_own ON ask_plan_items
	USING (tenant_id = current_tenant_id() AND user_id = current_user_id())
	WITH CHECK (tenant_id = current_tenant_id() AND user_id = current_user_id());

GRANT SELECT, INSERT, UPDATE ON ask_plan_items TO writ_app;

-- +goose Down
DROP TABLE ask_plan_items;
ALTER TABLE ask_messages DROP CONSTRAINT ask_messages_owner_key;
