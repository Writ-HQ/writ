-- +goose Up

-- Importing an audience from a Mailchimp export (decision 0092). An
-- import says where its file came from; a Mailchimp import records email
-- consent person by person with the source mailchimp, and suppresses the
-- addresses Mailchimp cleaned (reason imported) through messaging.
ALTER TABLE imports ADD COLUMN source text NOT NULL DEFAULT 'csv' CHECK (source IN ('csv', 'mailchimp'));
-- How many people of each kind a Mailchimp upload held, and how many of
-- its files were left out. Counts only.
ALTER TABLE imports ADD COLUMN mailchimp jsonb CHECK (mailchimp IS NULL OR (source = 'mailchimp' AND jsonb_typeof(mailchimp) = 'object'));

ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'volunteer_shift',
	'petition', 'event', 'mailchimp', 'other'
));

ALTER TABLE email_suppressions DROP CONSTRAINT email_suppressions_reason_check;
ALTER TABLE email_suppressions ADD CONSTRAINT email_suppressions_reason_check
	CHECK (reason IN ('bounced', 'complained', 'imported'));

-- +goose Down

-- Fails once a Mailchimp import has recorded consent or suppressed an
-- address: those records are kept, not rewritten.
ALTER TABLE email_suppressions DROP CONSTRAINT email_suppressions_reason_check;
ALTER TABLE email_suppressions ADD CONSTRAINT email_suppressions_reason_check
	CHECK (reason IN ('bounced', 'complained'));
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'volunteer_shift',
	'petition', 'event', 'other'
));
ALTER TABLE imports DROP COLUMN mailchimp;
ALTER TABLE imports DROP COLUMN source;
