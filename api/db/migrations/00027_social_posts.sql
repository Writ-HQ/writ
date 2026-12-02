-- +goose Up

-- Posts to a tenant's Facebook Pages, written by the team, approved by an
-- owner or admin, and published at a set time (docs/decisions/0025).
-- Owned by the social module.

CREATE TABLE social_posts (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	account_id    uuid NOT NULL,
	text          text NOT NULL CHECK (length(text) BETWEEN 1 AND 5000 AND btrim(text) <> ''),
	link          text CHECK (length(link) BETWEEN 1 AND 2000 AND link ~ '^https?://'),
	-- Null: as soon as it is approved.
	scheduled_for timestamptz,
	status        text NOT NULL DEFAULT 'draft'
		CHECK (status IN ('draft', 'pending', 'scheduled', 'publishing', 'published', 'failed')),
	failure       text CHECK (failure IN ('rejected', 'disconnected', 'unknown')),
	-- Why an owner or admin sent it back; cleared when it is next submitted.
	review_note   text CHECK (length(review_note) BETWEEN 1 AND 1000),
	created_by    uuid NOT NULL REFERENCES users (id),
	submitted_by  uuid REFERENCES users (id),
	submitted_at  timestamptz,
	approved_by   uuid REFERENCES users (id),
	approved_at   timestamptz,
	-- Meta's id for the published post.
	external_id   text CHECK (length(external_id) BETWEEN 1 AND 300),
	published_at  timestamptz,
	deleted_at    timestamptz,
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT social_posts_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT social_posts_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES social_accounts (tenant_id, id),
	CONSTRAINT social_posts_failure_when_failed CHECK ((status = 'failed') = (failure IS NOT NULL)),
	-- Approved means someone approved it; published means Meta has it.
	CONSTRAINT social_posts_approved CHECK (
		status NOT IN ('scheduled', 'publishing', 'published') OR (approved_by IS NOT NULL AND approved_at IS NOT NULL)),
	CONSTRAINT social_posts_published CHECK ((status = 'published') = (published_at IS NOT NULL)),
	-- A post being published is not deleted out from under the worker.
	CONSTRAINT social_posts_not_deleted_while_publishing CHECK (status <> 'publishing' OR deleted_at IS NULL)
);

CREATE INDEX social_posts_list_order ON social_posts (tenant_id, id DESC) WHERE deleted_at IS NULL;

CREATE TRIGGER social_posts_set_updated_at BEFORE UPDATE ON social_posts
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE social_posts ENABLE ROW LEVEL SECURITY;
ALTER TABLE social_posts FORCE ROW LEVEL SECURITY;

CREATE POLICY social_posts_tenant_isolation ON social_posts
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: posts are marked deleted; rows go only through the purge tool.
GRANT SELECT, INSERT, UPDATE ON social_posts TO writ_app;

CREATE POLICY social_posts_purge ON social_posts
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- +goose Down
DROP TABLE social_posts;
