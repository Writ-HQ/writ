-- +goose Up

-- Owned by the payments module (decision 0057): what a payment is for,
-- when another module asked for it (decision 0062). The payments module
-- keeps it without knowing what it means; when the payment is paid, it
-- hands it to whoever registered for that kind. A monthly payment's
-- renewals carry its first payment's purpose.
ALTER TABLE payments
	ADD COLUMN purpose_kind text CHECK (purpose_kind IN ('membership')),
	ADD COLUMN purpose_id   uuid,
	ADD CONSTRAINT payments_purpose_whole CHECK ((purpose_kind IS NULL) = (purpose_id IS NULL));

CREATE INDEX payments_purpose ON payments (purpose_id) WHERE purpose_id IS NOT NULL;

-- +goose Down
ALTER TABLE payments DROP COLUMN purpose_kind, DROP COLUMN purpose_id;
