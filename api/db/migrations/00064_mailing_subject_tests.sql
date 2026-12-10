-- +goose Up
-- Subject tests (decision 0061). A mailing may test a second subject, B,
-- against its own, A: when it is sent, two random groups of test_share
-- percent of its audience each get one, and the rest wait ('held') until
-- a winner is chosen, by clicks, by an owner or admin, or by default
-- (A, 24 hours after the test's end). Meanwhile the mailing is 'testing'.

ALTER TABLE mailings
	ADD COLUMN test_subject_en  text CHECK (length(test_subject_en) BETWEEN 1 AND 200 AND test_subject_en !~ '[[:cntrl:]]'),
	ADD COLUMN test_subject_fr  text CHECK (length(test_subject_fr) BETWEEN 1 AND 200 AND test_subject_fr !~ '[[:cntrl:]]'),
	ADD COLUMN test_share       smallint CHECK (test_share IN (10, 15, 20, 25)),
	ADD COLUMN test_wait_hours  smallint CHECK (test_wait_hours BETWEEN 1 AND 24),
	ADD COLUMN test_ends_at     timestamptz,
	ADD COLUMN winner           text CHECK (winner IN ('a', 'b')),
	ADD COLUMN winner_how       text CHECK (winner_how IN ('clicks', 'chosen', 'fallback')),
	ADD COLUMN winner_chosen_by uuid REFERENCES users (id),
	ADD COLUMN winner_chosen_at timestamptz,
	-- A test is whole: a share, a wait and subject B, in no language the
	-- mailing does not have.
	ADD CONSTRAINT mailings_test_whole CHECK (
		(test_share IS NULL) = (test_wait_hours IS NULL)
		AND (test_share IS NULL) = (test_subject_en IS NULL AND test_subject_fr IS NULL)),
	ADD CONSTRAINT mailings_test_languages CHECK (
		(test_subject_en IS NULL OR subject_en IS NOT NULL) AND (test_subject_fr IS NULL OR subject_fr IS NOT NULL)),
	-- Its end is set when it is sent; a winner only after that, whole.
	ADD CONSTRAINT mailings_test_ends CHECK (
		(test_ends_at IS NULL OR test_share IS NOT NULL) AND (test_ends_at IS NULL OR status NOT IN ('draft', 'scheduled'))),
	ADD CONSTRAINT mailings_winner_whole CHECK (
		(winner IS NULL) = (winner_how IS NULL) AND (winner IS NULL) = (winner_chosen_at IS NULL)
		AND (winner IS NULL OR test_ends_at IS NOT NULL)
		AND (winner_how IS NOT DISTINCT FROM 'chosen') = (winner_chosen_by IS NOT NULL)),
	ADD CONSTRAINT mailings_testing_has_test CHECK (status <> 'testing' OR (test_ends_at IS NOT NULL AND winner IS NULL));

ALTER TABLE mailings DROP CONSTRAINT mailings_status_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_status_check
	CHECK (status IN ('draft', 'scheduled', 'testing', 'sending', 'sent', 'cancelled'));
ALTER TABLE mailings DROP CONSTRAINT mailings_schedule_failure_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_schedule_failure_check
	CHECK (schedule_failure IN ('not_allowed', 'no_settings', 'list_gone', 'no_recipients', 'audience_too_small'));
ALTER TABLE mailings DROP CONSTRAINT mailings_scheduled_whole;
ALTER TABLE mailings ADD CONSTRAINT mailings_scheduled_whole CHECK (
	(status = 'scheduled' AND scheduled_at IS NOT NULL AND scheduled_by IS NOT NULL)
	OR (status = 'draft' AND scheduled_at IS NULL AND scheduled_by IS NULL)
	OR status IN ('testing', 'sending', 'sent', 'cancelled'));

-- variant is the group a recipient is in, or NULL for the rest; the rest
-- are 'held' while the test runs.
ALTER TABLE mailing_recipients
	ADD COLUMN variant text CHECK (variant IN ('a', 'b')),
	ADD CONSTRAINT mailing_recipients_held_rest CHECK (status <> 'held' OR variant IS NULL);
ALTER TABLE mailing_recipients DROP CONSTRAINT mailing_recipients_status_check;
ALTER TABLE mailing_recipients ADD CONSTRAINT mailing_recipients_status_check
	CHECK (status IN ('queued', 'held', 'sending', 'sent', 'failed', 'cancelled'));
ALTER TABLE mailing_recipients DROP CONSTRAINT mailing_recipients_sent_has_token;
ALTER TABLE mailing_recipients ADD CONSTRAINT mailing_recipients_sent_has_token
	CHECK (status IN ('queued', 'held', 'cancelled') OR unsubscribe_token_hash IS NOT NULL);

-- +goose Down
UPDATE mailing_recipients SET status = 'cancelled' WHERE status = 'held';
UPDATE mailings SET status = 'cancelled', finished_at = coalesce(finished_at, now()) WHERE status = 'testing';
UPDATE mailings SET schedule_failure = 'no_recipients' WHERE schedule_failure = 'audience_too_small';
ALTER TABLE mailings DROP CONSTRAINT mailings_schedule_failure_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_schedule_failure_check
	CHECK (schedule_failure IN ('not_allowed', 'no_settings', 'list_gone', 'no_recipients'));
ALTER TABLE mailing_recipients DROP CONSTRAINT mailing_recipients_sent_has_token;
ALTER TABLE mailing_recipients ADD CONSTRAINT mailing_recipients_sent_has_token
	CHECK (status IN ('queued', 'cancelled') OR unsubscribe_token_hash IS NOT NULL);
ALTER TABLE mailing_recipients DROP CONSTRAINT mailing_recipients_status_check;
ALTER TABLE mailing_recipients ADD CONSTRAINT mailing_recipients_status_check
	CHECK (status IN ('queued', 'sending', 'sent', 'failed', 'cancelled'));
ALTER TABLE mailing_recipients DROP CONSTRAINT mailing_recipients_held_rest, DROP COLUMN variant;
ALTER TABLE mailings DROP CONSTRAINT mailings_scheduled_whole;
ALTER TABLE mailings ADD CONSTRAINT mailings_scheduled_whole CHECK (
	(status = 'scheduled' AND scheduled_at IS NOT NULL AND scheduled_by IS NOT NULL)
	OR (status = 'draft' AND scheduled_at IS NULL AND scheduled_by IS NULL)
	OR status IN ('sending', 'sent', 'cancelled'));
ALTER TABLE mailings DROP CONSTRAINT mailings_status_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_status_check
	CHECK (status IN ('draft', 'scheduled', 'sending', 'sent', 'cancelled'));
ALTER TABLE mailings
	DROP CONSTRAINT mailings_testing_has_test,
	DROP CONSTRAINT mailings_winner_whole,
	DROP CONSTRAINT mailings_test_ends,
	DROP CONSTRAINT mailings_test_languages,
	DROP CONSTRAINT mailings_test_whole,
	DROP COLUMN winner_chosen_at,
	DROP COLUMN winner_chosen_by,
	DROP COLUMN winner_how,
	DROP COLUMN winner,
	DROP COLUMN test_ends_at,
	DROP COLUMN test_wait_hours,
	DROP COLUMN test_share,
	DROP COLUMN test_subject_fr,
	DROP COLUMN test_subject_en;
