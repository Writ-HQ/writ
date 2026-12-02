-- +goose Up

-- Signup forms (docs/decisions/0023), owned by the forms module: public
-- pages where people ask to get a tenant's email. Nothing is added until
-- the person follows the link sent to their address (double opt-in).

CREATE TABLE signup_forms (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	-- In the form's public link. Random, so forms cannot be listed by
	-- guessing.
	public_key text NOT NULL UNIQUE CHECK (public_key ~ '^[a-z0-9]{12}$'),
	-- The team's own name for it; the public never sees it.
	name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200 AND name = btrim(name)),
	status     text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
	title_en   text NOT NULL CHECK (length(title_en) BETWEEN 1 AND 200 AND title_en !~ '[[:cntrl:]]'),
	intro_en   text NOT NULL DEFAULT '' CHECK (length(intro_en) <= 2000),
	title_fr   text NOT NULL CHECK (length(title_fr) BETWEEN 1 AND 200 AND title_fr !~ '[[:cntrl:]]'),
	intro_fr   text NOT NULL DEFAULT '' CHECK (length(intro_fr) <= 2000),
	ask_phone  boolean NOT NULL DEFAULT false,
	-- Tags given to everyone who confirms. Tags deleted since are skipped.
	tag_ids    uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(tag_ids) <= 20),
	created_by uuid NOT NULL REFERENCES users (id),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT signup_forms_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE INDEX signup_forms_list_order ON signup_forms (tenant_id, id DESC) WHERE deleted_at IS NULL;

-- One request to join, through a form. Until it is confirmed it holds what
-- the person typed; confirming adds them (or finds them) and clears it, so
-- the person's record is the only copy. The link's token is made when the
-- email is sent, and only its hash is kept. Unconfirmed requests expire
-- after 7 days and are removed by the purge tool (decision 0021).
CREATE TABLE signup_submissions (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	form_id      uuid NOT NULL,
	status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed')),
	language     text NOT NULL CHECK (language IN ('en', 'fr')),
	first_name   text CHECK (length(first_name) BETWEEN 1 AND 100),
	last_name    text CHECK (length(last_name) <= 100),
	email        text CHECK (length(email) BETWEEN 3 AND 254),
	phone        text CHECK (phone ~ '^\+[1-9][0-9]{6,14}$'),
	token_hash   bytea UNIQUE CHECK (length(token_hash) = 32),
	link_sent_at timestamptz,
	expires_at   timestamptz NOT NULL,
	person_id    uuid,
	confirmed_at timestamptz,
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT signup_submissions_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT signup_submissions_form_fkey FOREIGN KEY (tenant_id, form_id) REFERENCES signup_forms (tenant_id, id),
	CONSTRAINT signup_submissions_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT signup_submissions_pending_has_details CHECK (
		status <> 'pending' OR (first_name IS NOT NULL AND last_name IS NOT NULL AND email IS NOT NULL)),
	CONSTRAINT signup_submissions_confirmed_is_cleared CHECK (status <> 'confirmed' OR (
		first_name IS NULL AND last_name IS NULL AND email IS NULL AND phone IS NULL
		AND person_id IS NOT NULL AND confirmed_at IS NOT NULL))
);

CREATE INDEX signup_submissions_pending ON signup_submissions (form_id, lower(email)) WHERE status = 'pending';
CREATE INDEX signup_submissions_person ON signup_submissions (person_id);

CREATE TRIGGER signup_forms_set_updated_at BEFORE UPDATE ON signup_forms
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER signup_submissions_set_updated_at BEFORE UPDATE ON signup_submissions
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE signup_forms ENABLE ROW LEVEL SECURITY;
ALTER TABLE signup_forms FORCE ROW LEVEL SECURITY;
ALTER TABLE signup_submissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE signup_submissions FORCE ROW LEVEL SECURITY;

CREATE POLICY signup_forms_tenant_isolation ON signup_forms
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY signup_submissions_tenant_isolation ON signup_submissions
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE: forms are marked deleted; requests go only through the purge
-- tool.
GRANT SELECT, INSERT, UPDATE ON signup_forms, signup_submissions TO writ_app;

CREATE POLICY signup_submissions_purge ON signup_submissions
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- A form's public link and a confirmation link carry a key or a token and
-- nothing else, so the tenant is not known until it is found. As with
-- find_unsubscribe (migration 00024), two narrow functions look up exactly
-- one key or token across tenants, through policies that apply to
-- writ_owner only and only to the value being looked up, and return ids.
CREATE POLICY signup_forms_public_lookup ON signup_forms
	FOR SELECT TO writ_owner
	USING (public_key = NULLIF(current_setting('app.signup_form_key', true), ''));
CREATE POLICY signup_submissions_token_lookup ON signup_submissions
	FOR SELECT TO writ_owner
	USING (token_hash = decode(NULLIF(current_setting('app.signup_token_hash', true), ''), 'hex'));

-- +goose StatementBegin
CREATE FUNCTION find_signup_form(p_key text)
RETURNS TABLE (tenant_id uuid, form_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_key IS NULL OR p_key !~ '^[a-z0-9]{12}$' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.signup_form_key', p_key, true);
	RETURN QUERY
		SELECT f.tenant_id, f.id FROM public.signup_forms f
		WHERE f.public_key = p_key AND f.status = 'open' AND f.deleted_at IS NULL;
	PERFORM set_config('app.signup_form_key', '', true);
END
$$;

CREATE FUNCTION find_signup(p_token_hash bytea)
RETURNS TABLE (tenant_id uuid, submission_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_token_hash IS NULL OR length(p_token_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.signup_token_hash', encode(p_token_hash, 'hex'), true);
	RETURN QUERY
		SELECT s.tenant_id, s.id FROM public.signup_submissions s
		WHERE s.token_hash = p_token_hash;
	PERFORM set_config('app.signup_token_hash', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_signup_form(text) FROM PUBLIC;
REVOKE ALL ON FUNCTION find_signup(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_signup_form(text) TO writ_app;
GRANT EXECUTE ON FUNCTION find_signup(bytea) TO writ_app;

-- +goose Down
DROP FUNCTION find_signup(bytea);
DROP FUNCTION find_signup_form(text);
DROP TABLE signup_submissions;
DROP TABLE signup_forms;
