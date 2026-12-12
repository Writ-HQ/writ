-- +goose Up

-- Who agreed to which version of Writ's legal pages, and when (decision
-- 0074). A row is written when an account is created through Writ's own
-- sign-up, with the date of the pages the person was shown. Kept for as
-- long as the account: the retention purge never touches it. Append-only;
-- a new version of the terms adds a row, it never changes one.
CREATE TABLE terms_acceptances (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	user_id     uuid NOT NULL REFERENCES users (id),
	version     text NOT NULL CHECK (version ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'),
	accepted_at timestamptz NOT NULL,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX terms_acceptances_user_id_idx ON terms_acceptances (user_id, accepted_at DESC);

ALTER TABLE terms_acceptances ENABLE ROW LEVEL SECURITY;
ALTER TABLE terms_acceptances FORCE ROW LEVEL SECURITY;

-- Keyed on the user, as security_events is. SELECT and INSERT only.
CREATE POLICY terms_acceptances_own_select ON terms_acceptances
	FOR SELECT USING (user_id = current_user_id());
CREATE POLICY terms_acceptances_own_insert ON terms_acceptances
	FOR INSERT WITH CHECK (user_id = current_user_id());

GRANT SELECT, INSERT ON terms_acceptances TO writ_app;
REVOKE UPDATE, DELETE, TRUNCATE ON terms_acceptances FROM writ_app;

-- +goose StatementBegin
CREATE FUNCTION terms_acceptances_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'terms_acceptances is append-only'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER terms_acceptances_no_update_or_delete
	BEFORE UPDATE OR DELETE ON terms_acceptances
	FOR EACH ROW EXECUTE FUNCTION terms_acceptances_reject_change();

CREATE TRIGGER terms_acceptances_no_truncate
	BEFORE TRUNCATE ON terms_acceptances
	FOR EACH STATEMENT EXECUTE FUNCTION terms_acceptances_reject_change();

-- +goose Down
DROP TABLE terms_acceptances;
DROP FUNCTION terms_acceptances_reject_change();
