-- +goose Up

-- Who sent a post back, and when (decision 0025), and an index for
-- listing posts by when they go out.
--
-- Numbered 00031 to follow the migrations of two open pull requests
-- (00029 list assignee version, 00030 tenant time zone); goose applies
-- migrations in order, so this merges after them.

ALTER TABLE social_posts
	ADD COLUMN sent_back_by uuid REFERENCES users (id),
	ADD COLUMN sent_back_at timestamptz,
	-- Both or neither, and only with the note they go with. A note written
	-- before this migration has neither.
	ADD CONSTRAINT social_posts_sent_back CHECK (
		(sent_back_by IS NULL) = (sent_back_at IS NULL) AND (sent_back_at IS NULL OR review_note IS NOT NULL));

-- The order=scheduled list: no time first, then soonest first.
CREATE INDEX social_posts_schedule_order ON social_posts (tenant_id, coalesce(scheduled_for, '-infinity'::timestamptz), id)
	WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX social_posts_schedule_order;
ALTER TABLE social_posts DROP CONSTRAINT social_posts_sent_back, DROP COLUMN sent_back_at, DROP COLUMN sent_back_by;
