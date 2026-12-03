-- +goose Up

-- Emailed invitations, sent at most once (decision 0010, update of
-- 2026-12-04). Owned by the tenants module.
--
-- email_sending_at is written in the same transaction that gives the
-- invitation its token, before the email goes. A job tried again finds it
-- and sends nothing, so an email the provider took but Writ failed to
-- record is never followed by a second one with another link. It is
-- cleared only when the provider said the message did not go.
--
-- email_rejected_at is when the provider refused the address for good.

ALTER TABLE invitations
	ADD COLUMN email_sending_at timestamptz,
	ADD COLUMN email_rejected_at timestamptz,
	ADD CONSTRAINT invitations_email_attempts_only_by_email
		CHECK ((email_sending_at IS NULL AND email_rejected_at IS NULL) OR delivery = 'email');

-- +goose Down
ALTER TABLE invitations
	DROP CONSTRAINT invitations_email_attempts_only_by_email,
	DROP COLUMN email_rejected_at,
	DROP COLUMN email_sending_at;
