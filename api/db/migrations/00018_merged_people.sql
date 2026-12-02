-- +goose Up

-- Owned by the contacts module. When two records are the same person, one
-- is merged into the other (docs/decisions/0018): the duplicate is
-- deleted, and merged_into says which record it became, so it is never
-- restored as a second copy.
ALTER TABLE people ADD COLUMN merged_into uuid;
ALTER TABLE people ADD CONSTRAINT people_merged_into_fkey FOREIGN KEY (tenant_id, merged_into)
	REFERENCES people (tenant_id, id);
ALTER TABLE people ADD CONSTRAINT people_merged_only_when_deleted
	CHECK (merged_into IS NULL OR (deleted_at IS NOT NULL AND merged_into <> id));

-- +goose Down
ALTER TABLE people DROP CONSTRAINT people_merged_only_when_deleted;
ALTER TABLE people DROP CONSTRAINT people_merged_into_fkey;
ALTER TABLE people DROP COLUMN merged_into;
