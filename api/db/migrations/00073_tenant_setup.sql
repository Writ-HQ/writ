-- +goose Up

-- Setting a workspace up (decision 0066, issue #130 part 3).
--
-- sections are the sidebar sections the workspace chose (the answers to
-- "what do you want to do first?"), which owners and admins change in
-- Settings. NULL is every section: every workspace made before. Hiding a
-- section changes the sidebar only, never what anyone may do.
--
-- province and government_level are plain details the owner gave, for
-- rules that may depend on them later; nothing reads them yet. A level of
-- government is only for an office or a campaign.
ALTER TABLE tenants
	ADD COLUMN sections text[],
	ADD COLUMN province text,
	ADD COLUMN government_level text,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]),
	ADD CONSTRAINT tenants_province_known CHECK (province IN (
		'AB', 'BC', 'MB', 'NB', 'NL', 'NS', 'NT', 'NU', 'ON', 'PE', 'QC', 'SK', 'YT'
	)),
	ADD CONSTRAINT tenants_government_level_known CHECK (government_level IN ('federal', 'provincial', 'municipal')),
	ADD CONSTRAINT tenants_government_level_kind CHECK (government_level IS NULL OR kind IN ('office', 'campaign'));

-- +goose Down
ALTER TABLE tenants
	DROP CONSTRAINT tenants_government_level_kind,
	DROP CONSTRAINT tenants_government_level_known,
	DROP CONSTRAINT tenants_province_known,
	DROP CONSTRAINT tenants_sections_known,
	DROP COLUMN government_level,
	DROP COLUMN province,
	DROP COLUMN sections;
