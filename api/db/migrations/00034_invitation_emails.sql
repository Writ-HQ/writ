-- +goose Up

-- Invitations sent by email (decision 0010, follow-up): how the person
-- gets the link, and when Writ emailed it. Owned by the tenants module.
--
-- An emailed invitation's link is made by the job that sends it, which
-- replaces token_hash; the token is never stored or returned.

ALTER TABLE invitations
	ADD COLUMN delivery text NOT NULL DEFAULT 'link' CHECK (delivery IN ('email', 'link')),
	ADD COLUMN emailed_at timestamptz,
	ADD CONSTRAINT invitations_emailed_only_by_email CHECK (emailed_at IS NULL OR delivery = 'email');

-- +goose Down
ALTER TABLE invitations DROP CONSTRAINT invitations_emailed_only_by_email, DROP COLUMN emailed_at, DROP COLUMN delivery;
