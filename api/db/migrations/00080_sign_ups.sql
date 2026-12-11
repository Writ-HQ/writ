-- +goose Up

-- Accounts being created on Writ's own sign-in pages (decision 0069,
-- phase 4): no account exists until the emailed code is right. `sealed`
-- holds the address, the name and the code, encrypted with the API's
-- SIGNIN_STATE_KEY, so the database alone reads none of them; it is
-- emptied once the account exists. The tries are counted here because the
-- rate limiter lets requests through when Redis is down, and six digits
-- must not be guessed.
--
-- A row belongs to no tenant and no user yet. Row-level security shows it
-- only to a transaction that already names its id (app.sign_up_id), which
-- only the visitor's sealed cookie and the job that emails the code hold.
CREATE TABLE sign_ups (
	id          uuid PRIMARY KEY,
	sealed      text CHECK (length(sealed) BETWEEN 1 AND 4000),
	tries       integer NOT NULL DEFAULT 0 CHECK (tries BETWEEN 0 AND 5),
	verified_at timestamptz,
	expires_at  timestamptz NOT NULL,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sign_ups_expires_idx ON sign_ups (expires_at);

-- +goose StatementBegin
CREATE FUNCTION current_sign_up_id() RETURNS uuid
LANGUAGE sql STABLE PARALLEL SAFE AS $$
	SELECT NULLIF(current_setting('app.sign_up_id', true), '')::uuid
$$;
-- +goose StatementEnd

ALTER TABLE sign_ups ENABLE ROW LEVEL SECURITY;
ALTER TABLE sign_ups FORCE ROW LEVEL SECURITY;

CREATE POLICY sign_ups_named ON sign_ups
	USING (id = current_sign_up_id()) WITH CHECK (id = current_sign_up_id());

GRANT SELECT, INSERT, UPDATE ON sign_ups TO writ_app;
REVOKE DELETE, TRUNCATE ON sign_ups FROM writ_app;

-- The daily purge removes those that ran out.
CREATE POLICY sign_ups_purge_select ON sign_ups
	FOR SELECT TO writ_owner USING (purging());
CREATE POLICY sign_ups_purge_delete ON sign_ups
	FOR DELETE TO writ_owner USING (purging());

-- +goose Down
DROP TABLE sign_ups;
DROP FUNCTION current_sign_up_id();
