-- +goose Up
-- Scheduled mailings (decision 0051). A draft an owner or admin schedules
-- waits as 'scheduled' until scheduled_at, when a job checks it again and
-- sends it as scheduled_by, or returns it to draft with schedule_failure
-- saying why. The audience is fixed when it goes out, not when scheduled.

ALTER TABLE mailings
	ADD COLUMN scheduled_at timestamptz,
	ADD COLUMN scheduled_by uuid REFERENCES users (id),
	ADD COLUMN schedule_failure text CHECK (schedule_failure IN ('not_allowed', 'no_settings', 'list_gone', 'no_recipients'));

ALTER TABLE mailings DROP CONSTRAINT mailings_status_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_status_check CHECK (status IN ('draft', 'scheduled', 'sending', 'sent', 'cancelled'));
ALTER TABLE mailings DROP CONSTRAINT mailings_sent_has_sender;
ALTER TABLE mailings ADD CONSTRAINT mailings_sent_has_sender CHECK ((status IN ('draft', 'scheduled')) = (sent_by IS NULL));
-- A scheduled mailing has its time and who scheduled it, and a draft has
-- neither. Once sent, both stay as a record.
ALTER TABLE mailings ADD CONSTRAINT mailings_scheduled_whole CHECK (
	(status = 'scheduled' AND scheduled_at IS NOT NULL AND scheduled_by IS NOT NULL)
	OR (status = 'draft' AND scheduled_at IS NULL AND scheduled_by IS NULL)
	OR status IN ('sending', 'sent', 'cancelled'));
ALTER TABLE mailings ADD CONSTRAINT mailings_failure_on_draft CHECK (schedule_failure IS NULL OR status = 'draft');

-- +goose Down
UPDATE mailings SET status = 'draft', scheduled_at = NULL, scheduled_by = NULL WHERE status = 'scheduled';
ALTER TABLE mailings DROP CONSTRAINT mailings_failure_on_draft;
ALTER TABLE mailings DROP CONSTRAINT mailings_scheduled_whole;
ALTER TABLE mailings DROP CONSTRAINT mailings_sent_has_sender;
ALTER TABLE mailings ADD CONSTRAINT mailings_sent_has_sender CHECK ((status = 'draft') = (sent_by IS NULL));
ALTER TABLE mailings DROP CONSTRAINT mailings_status_check;
ALTER TABLE mailings ADD CONSTRAINT mailings_status_check CHECK (status IN ('draft', 'sending', 'sent', 'cancelled'));
ALTER TABLE mailings DROP COLUMN schedule_failure, DROP COLUMN scheduled_by, DROP COLUMN scheduled_at;
