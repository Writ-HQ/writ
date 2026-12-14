-- +goose Up

-- When a person finished or skipped the welcome tour of the app: a short
-- set of steps shown once per person, the first time they open a
-- workspace. NULL means not yet. Not personal data.
--
-- Everyone already here has used Writ, so they are marked as having seen
-- it: adding the column with a default fills every existing row (as DDL,
-- outside row-level security), then the default goes, so new people start
-- with NULL.
ALTER TABLE users ADD COLUMN tour_seen_at timestamptz DEFAULT now();
ALTER TABLE users ALTER COLUMN tour_seen_at DROP DEFAULT;

-- The API changes only the columns it is granted (migration 00006); this is
-- one more. Row-level security keeps it to the caller's own row.
GRANT UPDATE (tour_seen_at) ON users TO writ_app;

-- +goose Down
REVOKE UPDATE (tour_seen_at) ON users FROM writ_app;
ALTER TABLE users DROP COLUMN tour_seen_at;
