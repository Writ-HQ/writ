-- +goose Up

-- Pictures for posts (docs/decisions/0034). Owned by the social module.
-- The file itself is in the file store (decision 0032) under
-- tenants/<tenant id>/media/<id>.jpg, checked here as for imports and
-- exports, so a row can only ever point at its own tenant's folder.
-- Writ keeps a fresh JPEG of every upload, with no metadata.
--
-- A picture belongs to at most one post, at one place in its order, with
-- its alternative text. One attached to no post for a day is removed by
-- the purge tool, file and row (updated_at says since when).

CREATE TABLE social_media (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	file_key     text NOT NULL,
	content_type text NOT NULL CHECK (content_type = 'image/jpeg'),
	byte_size    integer NOT NULL CHECK (byte_size BETWEEN 1 AND 8388608),
	width        integer NOT NULL CHECK (width BETWEEN 1 AND 100000),
	height       integer NOT NULL CHECK (height BETWEEN 1 AND 100000),
	post_id      uuid,
	position     smallint CHECK (position BETWEEN 0 AND 9),
	alt_text     text CHECK (length(alt_text) BETWEEN 1 AND 1000 AND btrim(alt_text) <> ''),
	uploaded_by  uuid NOT NULL REFERENCES users (id),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT social_media_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT social_media_file_key_is_its_own
		CHECK (file_key = 'tenants/' || tenant_id || '/media/' || id || '.jpg'),
	-- A post of the same tenant only.
	CONSTRAINT social_media_post_fkey FOREIGN KEY (tenant_id, post_id) REFERENCES social_posts (tenant_id, id),
	CONSTRAINT social_media_place_on_a_post CHECK ((post_id IS NULL) = (position IS NULL)),
	CONSTRAINT social_media_post_position_key UNIQUE (post_id, position)
);

CREATE INDEX social_media_loose ON social_media (tenant_id, updated_at) WHERE post_id IS NULL;

CREATE TRIGGER social_media_set_updated_at BEFORE UPDATE ON social_media
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE social_media ENABLE ROW LEVEL SECURITY;
ALTER TABLE social_media FORCE ROW LEVEL SECURITY;

CREATE POLICY social_media_tenant_isolation ON social_media
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: rows go only through the purge tool.
GRANT SELECT, INSERT, UPDATE ON social_media TO writ_app;

CREATE POLICY social_media_purge ON social_media
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- Instagram publishes in two steps (decision 0034): the container Meta
-- made for an approved post, kept between the steps so that a retry
-- publishes that container, never a second one. Any change or new
-- approval forgets it.
ALTER TABLE social_posts ADD COLUMN container_id text CHECK (container_id ~ '^[0-9]{1,30}$');
ALTER TABLE social_posts ADD COLUMN container_at timestamptz;
ALTER TABLE social_posts ADD CONSTRAINT social_posts_container_with_time
	CHECK ((container_id IS NULL) = (container_at IS NULL));

-- +goose Down
ALTER TABLE social_posts DROP CONSTRAINT social_posts_container_with_time;
ALTER TABLE social_posts DROP COLUMN container_at;
ALTER TABLE social_posts DROP COLUMN container_id;
-- The files stay in the store; the bucket keeps them until removed by hand.
DROP TABLE social_media;
