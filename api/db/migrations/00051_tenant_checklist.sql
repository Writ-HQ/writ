-- +goose Up
-- The getting-started checklist on Today (decision 0053). Its items are
-- worked out from what the workspace holds, so nothing about them is
-- stored; only that an owner or admin hid it, for everyone, and when.

ALTER TABLE tenants ADD COLUMN checklist_hidden_at timestamptz;

-- +goose Down
ALTER TABLE tenants DROP COLUMN checklist_hidden_at;
