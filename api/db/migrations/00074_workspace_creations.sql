-- +goose Up

-- Who created which workspace, and whether it started on a trial
-- (decision 0067, issue #130 part 4). It is the user's own record, not the
-- workspace's: row-level security keys it on app.user_id, like
-- security_events, so it is read without acting as any tenant. The
-- tenants module writes a row in the transaction that creates the
-- workspace, and reads it for two limits on self-service:
--
--   * at most three workspaces a day per person (platform administrators,
--     who set workspaces up for others, are not limited);
--   * only a person's first workspace starts on a trial.
--
-- Rows are never changed or deleted. Workspaces made before this have
-- none: none of them started on a trial made by self-service.
CREATE TABLE workspace_creations (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	user_id    uuid NOT NULL REFERENCES users (id),
	tenant_id  uuid NOT NULL UNIQUE REFERENCES tenants (id),
	trial      boolean NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX workspace_creations_user_created_idx ON workspace_creations (user_id, created_at DESC);

ALTER TABLE workspace_creations ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_creations FORCE ROW LEVEL SECURITY;

CREATE POLICY workspace_creations_own_select ON workspace_creations
	FOR SELECT USING (user_id = current_user_id());
CREATE POLICY workspace_creations_own_insert ON workspace_creations
	FOR INSERT WITH CHECK (user_id = current_user_id());

GRANT SELECT, INSERT ON workspace_creations TO writ_app;
REVOKE UPDATE, DELETE, TRUNCATE ON workspace_creations FROM writ_app;

-- +goose StatementBegin
CREATE FUNCTION workspace_creations_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'workspace_creations is append-only'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER workspace_creations_no_update_or_delete
	BEFORE UPDATE OR DELETE ON workspace_creations
	FOR EACH ROW EXECUTE FUNCTION workspace_creations_reject_change();

CREATE TRIGGER workspace_creations_no_truncate
	BEFORE TRUNCATE ON workspace_creations
	FOR EACH STATEMENT EXECUTE FUNCTION workspace_creations_reject_change();

-- +goose Down
DROP TABLE workspace_creations;
DROP FUNCTION workspace_creations_reject_change();
