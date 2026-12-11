-- +goose Up

-- Owned by the petitions module (decision 0068): petitions and the
-- signatures on them, in the petitions pack (campaigns, advocacy groups
-- and charities).
--
-- Both are tenant-scoped, under forced row-level security, and writ_app
-- may not DELETE from them: petitions are deleted (deleted_at) and a
-- signature is removed (status). Only the purge tool deletes rows. What a
-- stranger typed into a petition's page, postal codes and comments are
-- personal data: never log them.

-- A petition: what it says, in English, French or both, who it is
-- addressed to, and what its page asks for. Its page is
-- /petitions/<public_key>, shown while it is open.
CREATE TABLE petitions (
	id              uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id       uuid NOT NULL REFERENCES tenants (id),
	title_en        text CHECK (length(title_en) BETWEEN 1 AND 200 AND title_en = btrim(title_en) AND title_en !~ '[[:cntrl:]]'),
	title_fr        text CHECK (length(title_fr) BETWEEN 1 AND 200 AND title_fr = btrim(title_fr) AND title_fr !~ '[[:cntrl:]]'),
	statement_en    text NOT NULL DEFAULT '' CHECK (length(statement_en) <= 8000),
	statement_fr    text NOT NULL DEFAULT '' CHECK (length(statement_fr) <= 8000),
	addressed_to    text NOT NULL DEFAULT '' CHECK (length(addressed_to) <= 200 AND addressed_to !~ '[[:cntrl:]]'),
	goal            integer CHECK (goal BETWEEN 1 AND 10000000),
	show_count      boolean NOT NULL DEFAULT true,
	ask_postal_code boolean NOT NULL DEFAULT false,
	ask_comment     boolean NOT NULL DEFAULT false,
	tag_ids         uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(tag_ids) <= 10),
	status          text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'open', 'closed')),
	closes_at       timestamptz,
	opened_at       timestamptz,
	closed_at       timestamptz,
	public_key      text NOT NULL UNIQUE CHECK (public_key ~ '^[a-z0-9]{12}$'),
	created_by      uuid REFERENCES users (id),
	deleted_at      timestamptz,
	created_at      timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT petitions_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT petitions_titled CHECK (title_en IS NOT NULL OR title_fr IS NOT NULL)
);

CREATE INDEX petitions_list ON petitions (tenant_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX petitions_deleted ON petitions (deleted_at) WHERE deleted_at IS NOT NULL;

-- A signature. The public signs on the petition's page (pending, with
-- what they typed and the link's token) until they follow the link in
-- their email, within 7 days: then the person is found or added, and the
-- names and address typed are cleared (confirmed). Someone who had
-- already signed gets nothing more (duplicate). The team may remove a
-- signature (removed), which clears its postal code and comment.
CREATE TABLE petition_signatures (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	petition_id   uuid NOT NULL,
	person_id     uuid,
	status        text NOT NULL CHECK (status IN ('pending', 'confirmed', 'duplicate', 'removed')),
	language      text NOT NULL CHECK (language IN ('en', 'fr')),
	first_name    text CHECK (length(first_name) BETWEEN 1 AND 100),
	last_name     text CHECK (length(last_name) <= 100),
	email         text CHECK (length(email) BETWEEN 3 AND 254),
	postal_code   text CHECK (length(postal_code) BETWEEN 3 AND 10 AND postal_code ~ '^[A-Z0-9][A-Z0-9 -]*[A-Z0-9]$'),
	comment       text CHECK (length(comment) BETWEEN 1 AND 500),
	keep_informed boolean NOT NULL DEFAULT false,
	token_hash    bytea UNIQUE CHECK (length(token_hash) = 32),
	link_sent_at  timestamptz,
	expires_at    timestamptz,
	confirmed_at  timestamptz,
	removed_by    uuid REFERENCES users (id),
	removed_at    timestamptz,
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT petition_signatures_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT petition_signatures_petition_fkey FOREIGN KEY (tenant_id, petition_id) REFERENCES petitions (tenant_id, id),
	CONSTRAINT petition_signatures_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT petition_signatures_pending_has_details CHECK (status <> 'pending' OR (
		person_id IS NULL AND first_name IS NOT NULL AND last_name IS NOT NULL AND email IS NOT NULL AND expires_at IS NOT NULL)),
	CONSTRAINT petition_signatures_others_cleared CHECK (status = 'pending' OR (
		person_id IS NOT NULL AND first_name IS NULL AND last_name IS NULL AND email IS NULL AND confirmed_at IS NOT NULL)),
	CONSTRAINT petition_signatures_removed_cleared CHECK (status <> 'removed' OR (
		postal_code IS NULL AND comment IS NULL AND removed_at IS NOT NULL))
);

-- One signature per person on a petition, however many times they sign.
CREATE UNIQUE INDEX petition_signatures_one_per_person ON petition_signatures (tenant_id, petition_id, person_id)
	WHERE status = 'confirmed';
CREATE INDEX petition_signatures_list ON petition_signatures (petition_id, confirmed_at DESC, id DESC) WHERE status = 'confirmed';
CREATE INDEX petition_signatures_person ON petition_signatures (person_id);
CREATE INDEX petition_signatures_pending ON petition_signatures (petition_id, lower(email)) WHERE status = 'pending';
CREATE INDEX petition_signatures_expired ON petition_signatures (expires_at) WHERE status = 'pending';

CREATE TRIGGER petitions_set_updated_at BEFORE UPDATE ON petitions
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER petition_signatures_set_updated_at BEFORE UPDATE ON petition_signatures
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE petitions ENABLE ROW LEVEL SECURITY;
ALTER TABLE petitions FORCE ROW LEVEL SECURITY;
ALTER TABLE petition_signatures ENABLE ROW LEVEL SECURITY;
ALTER TABLE petition_signatures FORCE ROW LEVEL SECURITY;

CREATE POLICY petitions_tenant_isolation ON petitions
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY petition_signatures_tenant_isolation ON petition_signatures
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON petitions, petition_signatures TO writ_app;

-- A petition's page and a confirmation link carry a key or a token and
-- nothing else, so the tenant is not known until it is found. As for
-- shifts (migration 00069), two narrow functions look up exactly one key
-- or token across tenants, through policies that apply to writ_owner only
-- and only to the value being looked up, and return ids.
CREATE POLICY petitions_public_lookup ON petitions
	FOR SELECT TO writ_owner
	USING (public_key = NULLIF(current_setting('app.petition_key', true), ''));
CREATE POLICY petition_signatures_token_lookup ON petition_signatures
	FOR SELECT TO writ_owner
	USING (token_hash = decode(NULLIF(current_setting('app.petition_signature_token_hash', true), ''), 'hex'));

-- +goose StatementBegin
CREATE FUNCTION find_petition(p_key text)
RETURNS TABLE (tenant_id uuid, petition_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_key IS NULL OR p_key !~ '^[a-z0-9]{12}$' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.petition_key', p_key, true);
	RETURN QUERY
		SELECT p.tenant_id, p.id FROM public.petitions p
		WHERE p.public_key = p_key AND p.status = 'open' AND p.deleted_at IS NULL;
	PERFORM set_config('app.petition_key', '', true);
END
$$;

CREATE FUNCTION find_petition_signature(p_token_hash bytea)
RETURNS TABLE (tenant_id uuid, signature_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_token_hash IS NULL OR length(p_token_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.petition_signature_token_hash', encode(p_token_hash, 'hex'), true);
	RETURN QUERY
		SELECT s.tenant_id, s.id FROM public.petition_signatures s
		WHERE s.token_hash = p_token_hash;
	PERFORM set_config('app.petition_signature_token_hash', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_petition(text) FROM PUBLIC;
REVOKE ALL ON FUNCTION find_petition_signature(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_petition(text) TO writ_app;
GRANT EXECUTE ON FUNCTION find_petition_signature(bytea) TO writ_app;

-- Consent given by ticking "keep me informed" on a petition's page is
-- recorded as its own source. consent_events is the contacts module's;
-- only its list of sources changes.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'volunteer_shift',
	'petition', 'other'
));

-- +goose Down
-- Fails once consent has been recorded from a petition's page.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'volunteer_shift', 'other'
));
DROP FUNCTION find_petition_signature(bytea);
DROP FUNCTION find_petition(text);
DROP TABLE petition_signatures;
DROP TABLE petitions;
