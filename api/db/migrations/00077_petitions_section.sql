-- +goose Up

-- Petitions get a sidebar section a workspace may show or hide (decision
-- 0068, issue #131 part two), after Signup forms.
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'petitions', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]);

-- +goose Down
UPDATE tenants SET sections = array_remove(sections, 'petitions') WHERE 'petitions' = ANY (sections);
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]);
