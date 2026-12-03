-- +goose Up

-- Setting a list's assignees replaces them all, so two people changing
-- them at once could overwrite each other. The version goes up with each
-- change; a request made from an older version is refused (409).
ALTER TABLE lists ADD COLUMN assignees_version integer NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE lists DROP COLUMN assignees_version;
