-- +goose Up

-- Owned by the messaging module (decision 0051): a fourth switch, the
-- email to a member before their membership ends (decision 0062). Its
-- text is the workspace's own, like the welcome's and the birthday's.
ALTER TABLE automatic_messages DROP CONSTRAINT automatic_messages_kind_check;
ALTER TABLE automatic_messages ADD CONSTRAINT automatic_messages_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending'));
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending'));

-- +goose Down
DELETE FROM automatic_sends WHERE kind = 'membership_ending';
DELETE FROM automatic_messages WHERE kind = 'membership_ending';
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet'));
ALTER TABLE automatic_messages DROP CONSTRAINT automatic_messages_kind_check;
ALTER TABLE automatic_messages ADD CONSTRAINT automatic_messages_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet'));
