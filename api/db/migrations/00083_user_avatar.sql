-- +goose Up

-- The face a person chose for themselves on the profile page (decision
-- 0073): an id from the web app's avatar set, such as "profiles/flower-bob".
-- NULL means the face picked from their id. Not personal data: it is a
-- choice among drawings, never a photo.
ALTER TABLE users
	ADD COLUMN avatar text CHECK (avatar ~ '^[a-z]{1,20}/[a-z0-9-]{1,40}$');

-- The API changes only the columns it is granted (migration 00006); this is
-- one more. Row-level security keeps it to the caller's own row.
GRANT UPDATE (avatar) ON users TO writ_app;

-- +goose Down
REVOKE UPDATE (avatar) ON users FROM writ_app;
ALTER TABLE users DROP COLUMN avatar;
