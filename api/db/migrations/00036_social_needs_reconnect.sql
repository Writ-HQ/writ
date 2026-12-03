-- +goose Up

-- When Meta says an account's token no longer works (revoked, expired, or
-- the password changed: decision 0029), the account is marked as needing
-- to be connected again, so the screens can say so before more replies
-- and posts fail. Connecting it again, disconnecting it, or a reply or
-- post that goes through clears the mark. Owned by the social module.
--
-- Numbered 00036 to follow 00035 (erased fingerprints) in an open pull
-- request; goose applies migrations in order, so this merges after it.

ALTER TABLE social_accounts
	ADD COLUMN needs_reconnect_since timestamptz,
	ADD CONSTRAINT social_accounts_needs_reconnect_while_connected
		CHECK (needs_reconnect_since IS NULL OR status = 'connected');

-- +goose Down
ALTER TABLE social_accounts
	DROP CONSTRAINT social_accounts_needs_reconnect_while_connected,
	DROP COLUMN needs_reconnect_since;
