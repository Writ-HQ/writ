-- +goose Up

-- Ask Writ (decision 0102, owned by the assist module): a member asks
-- about the workspace's people, cases and tasks in their own words, and
-- an assistant that only reads answers.
--
-- A conversation is private to whoever asked: row-level security shows it
-- to that member alone, in that workspace, whatever their role. The text
-- may hold personal data: never log it. writ_app may not DELETE; the
-- purge tool removes conversations after 30 days, and at once when a
-- person they used is erased.
CREATE TABLE ask_conversations (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	user_id     uuid NOT NULL REFERENCES users (id),
	-- Everyone whose record the assistant saw, so that erasing one of them
	-- removes the conversation. Not a foreign key: it is a list.
	person_ids  uuid[] NOT NULL DEFAULT '{}',
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT ask_conversations_owner_key UNIQUE (tenant_id, user_id, id)
);

CREATE INDEX ask_conversations_people ON ask_conversations USING gin (person_ids);

CREATE TABLE ask_messages (
	id              uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id       uuid NOT NULL REFERENCES tenants (id),
	user_id         uuid NOT NULL REFERENCES users (id),
	conversation_id uuid NOT NULL,
	question        text NOT NULL CHECK (length(question) BETWEEN 1 AND 1000),
	status          text NOT NULL DEFAULT 'pending'
		CHECK (status IN ('pending', 'answered', 'over_allowance', 'failed')),
	answer          text NOT NULL DEFAULT '' CHECK (length(answer) <= 8000),
	-- What it looked at, in order: kinds and counts only.
	steps           jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(steps) = 'array' AND octet_length(steps::text) <= 16384),
	-- The records it was shown, so the answer's links and the next
	-- question can name them.
	records         jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(records) = 'array' AND octet_length(records::text) <= 262144),
	answered_at     timestamptz,
	created_at      timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT ask_messages_conversation_fkey FOREIGN KEY (tenant_id, user_id, conversation_id)
		REFERENCES ask_conversations (tenant_id, user_id, id) ON DELETE CASCADE,
	CONSTRAINT ask_messages_answered CHECK ((status = 'pending') = (answered_at IS NULL))
);

CREATE INDEX ask_messages_conversation ON ask_messages (tenant_id, user_id, conversation_id, id);
-- One question at a time in a conversation.
CREATE UNIQUE INDEX ask_messages_one_pending ON ask_messages (conversation_id) WHERE status = 'pending';

CREATE TRIGGER ask_conversations_set_updated_at BEFORE UPDATE ON ask_conversations
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER ask_messages_set_updated_at BEFORE UPDATE ON ask_messages
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE ask_conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE ask_conversations FORCE ROW LEVEL SECURITY;
ALTER TABLE ask_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE ask_messages FORCE ROW LEVEL SECURITY;

CREATE POLICY ask_conversations_own ON ask_conversations
	USING (tenant_id = current_tenant_id() AND user_id = current_user_id())
	WITH CHECK (tenant_id = current_tenant_id() AND user_id = current_user_id());
CREATE POLICY ask_messages_own ON ask_messages
	USING (tenant_id = current_tenant_id() AND user_id = current_user_id())
	WITH CHECK (tenant_id = current_tenant_id() AND user_id = current_user_id());

-- The purge tool acts for no user.
CREATE POLICY ask_conversations_purge_read ON ask_conversations
	FOR SELECT TO writ_owner USING (tenant_id = current_tenant_id() AND purging());
CREATE POLICY ask_conversations_purge ON ask_conversations
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

GRANT SELECT, INSERT, UPDATE ON ask_conversations, ask_messages TO writ_app;

-- +goose Down
DROP TABLE ask_messages;
DROP TABLE ask_conversations;
