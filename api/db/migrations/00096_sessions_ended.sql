-- +goose Up

-- When a person's logins were last ended: every sign-in that started
-- before this is refused (decision 0069, "Signing out everywhere"). Set
-- by a password reset. NULL means never. Not personal data.
--
-- Zitadel keeps refresh tokens working after a password reset and has no
-- way for Writ to revoke another person's, so the API compares this with
-- the sign-in time Zitadel reports for each token (auth_time, from token
-- introspection).
ALTER TABLE users ADD COLUMN sessions_ended_at timestamptz;

-- The API changes only the columns it is granted (migration 00006); this is
-- one more. Row-level security keeps it to the caller's own row.
GRANT UPDATE (sessions_ended_at) ON users TO writ_app;

-- +goose Down
REVOKE UPDATE (sessions_ended_at) ON users FROM writ_app;
ALTER TABLE users DROP COLUMN sessions_ended_at;
