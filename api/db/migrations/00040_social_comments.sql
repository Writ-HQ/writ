-- +goose Up

-- Comments on the Facebook Pages' and Instagram accounts' posts, in the
-- social inbox beside conversations (docs/decisions/0035). Owned by the
-- social module.
--
-- A comment thread is one person's comments on one post: a row of
-- social_threads of kind 'comments', so linking it to a person, marking
-- it done or read, deleting it, merging people (MoveThreads) and the
-- purges work as they do for conversations. Its comments, and the
-- Page's public replies to them, are in social_comments.

ALTER TABLE social_threads
	ADD COLUMN kind text NOT NULL DEFAULT 'messages' CHECK (kind IN ('messages', 'comments')),
	-- Meta's id for the post commented on: a Page post is <page>_<post>,
	-- an Instagram media id is digits.
	ADD COLUMN post_external_id text CHECK (post_external_id ~ '^[0-9]{1,30}(_[0-9]{1,30})?$'),
	-- The post's address on Facebook, when Meta gives it.
	ADD COLUMN post_url text CHECK (length(post_url) <= 500 AND post_url ~ '^https://([a-z0-9-]+\.)*(facebook\.com|instagram\.com)/'),
	ADD CONSTRAINT social_threads_post_for_comments CHECK (
		(kind = 'comments' AND post_external_id IS NOT NULL)
		OR (kind = 'messages' AND post_external_id IS NULL AND post_url IS NULL));

-- One conversation per person on an account, as before; one comment
-- thread per person per post.
DROP INDEX social_threads_one_per_participant;
CREATE UNIQUE INDEX social_threads_one_per_participant ON social_threads (account_id, participant_id)
	WHERE deleted_at IS NULL AND kind = 'messages';
CREATE UNIQUE INDEX social_threads_one_per_commenter ON social_threads (account_id, post_external_id, participant_id)
	WHERE deleted_at IS NULL AND kind = 'comments';
-- Erasing a person removes every comment thread of the same commenter on
-- the same account.
CREATE INDEX social_threads_commenter ON social_threads (account_id, participant_id) WHERE kind = 'comments';

-- One comment: from the person (in), or from the Page or account (out):
-- a public reply sent through Writ, or one made in Meta's own tools.
-- Writ keeps the text, not pictures or stickers.
CREATE TABLE social_comments (
	id                 uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id          uuid NOT NULL REFERENCES tenants (id),
	thread_id          uuid NOT NULL,
	account_id         uuid NOT NULL,
	direction          text NOT NULL CHECK (direction IN ('in', 'out')),
	-- Meta's id for the comment; empty for a reply not yet sent.
	external_id        text CHECK (external_id ~ '^[0-9]{1,30}(_[0-9]{1,30}){0,2}$'),
	-- Meta's id for the comment this one answers on Meta, if it is a reply.
	parent_external_id text CHECK (parent_external_id ~ '^[0-9]{1,30}(_[0-9]{1,30}){0,2}$'),
	-- The comment a reply through Writ answers.
	reply_to           uuid,
	text               text CHECK (length(text) BETWEEN 1 AND 8000),
	status             text NOT NULL CHECK (status IN ('received', 'queued', 'sending', 'sent', 'failed')),
	failure            text CHECK (failure IN ('rejected', 'disconnected', 'unknown')),
	sent_by            uuid REFERENCES users (id),
	-- Hidden on Meta: seen only by its author and their friends.
	hidden             boolean NOT NULL DEFAULT false,
	edited_at          timestamptz,
	-- Removed on Meta, by its author or through Writ: the text is gone.
	removed_at         timestamptz,
	-- A change asked for through Writ and not yet made by Meta, and why
	-- the last one failed.
	moderation         text CHECK (moderation IN ('hide', 'unhide', 'delete')),
	moderation_failure text CHECK (moderation_failure IN ('rejected', 'disconnected', 'unknown')),
	moderated_by       uuid REFERENCES users (id),
	occurred_at        timestamptz NOT NULL,
	created_at         timestamptz NOT NULL DEFAULT now(),
	updated_at         timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT social_comments_tenant_id_id_key UNIQUE (tenant_id, id),
	-- Meta sends a comment again when unsure it was taken; it is kept once.
	CONSTRAINT social_comments_once UNIQUE (account_id, external_id),
	CONSTRAINT social_comments_thread_fkey FOREIGN KEY (tenant_id, thread_id) REFERENCES social_threads (tenant_id, id),
	CONSTRAINT social_comments_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES social_accounts (tenant_id, id),
	CONSTRAINT social_comments_reply_to_fkey FOREIGN KEY (tenant_id, reply_to) REFERENCES social_comments (tenant_id, id),
	CONSTRAINT social_comments_direction_status CHECK (
		(direction = 'in' AND status = 'received' AND sent_by IS NULL AND external_id IS NOT NULL AND reply_to IS NULL)
		OR (direction = 'out' AND status <> 'received')),
	CONSTRAINT social_comments_failure_when_failed CHECK ((status = 'failed') = (failure IS NOT NULL)),
	CONSTRAINT social_comments_removed_has_no_text CHECK (removed_at IS NULL OR text IS NULL),
	CONSTRAINT social_comments_moderation_of_theirs CHECK (
		(moderation IS NULL AND moderation_failure IS NULL) OR direction = 'in'),
	CONSTRAINT social_comments_moderation_by CHECK (moderation IS NULL OR moderated_by IS NOT NULL)
);

CREATE INDEX social_comments_thread_order ON social_comments (thread_id, occurred_at DESC, id DESC);
CREATE INDEX social_comments_sending ON social_comments (account_id) WHERE status = 'sending' AND external_id IS NULL;

CREATE TRIGGER social_comments_set_updated_at BEFORE UPDATE ON social_comments
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE social_comments ENABLE ROW LEVEL SECURITY;
ALTER TABLE social_comments FORCE ROW LEVEL SECURITY;

CREATE POLICY social_comments_tenant_isolation ON social_comments
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: a comment removed on Meta loses its text; rows go only
-- through the purge tool.
GRANT SELECT, INSERT, UPDATE ON social_comments TO writ_app;

CREATE POLICY social_comments_purge ON social_comments
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- +goose Down
DROP TABLE social_comments;
-- The comment threads go with their comments, so the old index holds
-- again. Only this migration's owner removes them, outside the purge.
ALTER TABLE social_threads NO FORCE ROW LEVEL SECURITY;
DELETE FROM social_threads WHERE kind = 'comments';
ALTER TABLE social_threads FORCE ROW LEVEL SECURITY;
DROP INDEX social_threads_commenter;
DROP INDEX social_threads_one_per_commenter;
DROP INDEX social_threads_one_per_participant;
CREATE UNIQUE INDEX social_threads_one_per_participant ON social_threads (account_id, participant_id)
	WHERE deleted_at IS NULL;
ALTER TABLE social_threads
	DROP CONSTRAINT social_threads_post_for_comments,
	DROP COLUMN post_url,
	DROP COLUMN post_external_id,
	DROP COLUMN kind;
