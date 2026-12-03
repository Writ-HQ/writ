-- +goose Up

-- The number beside Inbox (GET .../inbox-summary) is read on every page
-- of the web app: open, unread conversations on connected accounts
-- (decision 0024). This partial index holds only those conversations, so
-- counting them reads a handful of entries, not the tenant's inbox;
-- account_id is in it for the join to the account's status.
--
-- Numbered 00033: 00032 belongs to another change in flight, and goose
-- applies migrations in order.
--
-- The order=scheduled list of posts already has its index
-- (social_posts_schedule_order, 00031), and the inbox its order
-- (social_threads_inbox_order, 00026); keyed cursors use them as they are.

CREATE INDEX social_threads_unread_open ON social_threads (tenant_id, account_id)
	WHERE deleted_at IS NULL AND status = 'open' AND unread;

-- +goose Down
DROP INDEX social_threads_unread_open;
