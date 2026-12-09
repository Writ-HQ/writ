-- +goose Up

-- Owned by the apikeys module (decision 0056): the keys other tools use to
-- call the API for a workspace, and how often each is used.
--
-- Both tables are tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from them: a key is revoked, never deleted. Only
-- a hash of each key's secret is kept; the secret itself is shown once.

-- A key acts as the member who made it (user_id), with role or that
-- member's own role, whichever is lower.
CREATE TABLE api_keys (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	user_id      uuid NOT NULL REFERENCES users (id),
	name         text NOT NULL CHECK (
		length(name) BETWEEN 1 AND 100 AND name = btrim(name) AND name !~ '[[:cntrl:]]'
	),
	role         text NOT NULL CHECK (role IN ('admin', 'staff', 'volunteer')),
	-- The start of the key, shown to tell keys apart.
	prefix       text NOT NULL CHECK (prefix ~ '^writ_[A-Za-z0-9_-]{6}$'),
	-- SHA-256 of the whole key. The secret has 256 bits, so a slow hash
	-- would add nothing.
	secret_hash  bytea NOT NULL CHECK (length(secret_hash) = 32),
	expires_at   timestamptz,
	last_used_at timestamptz,
	revoked_at   timestamptz,
	revoked_by   uuid REFERENCES users (id),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT api_keys_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT api_keys_secret_hash_key UNIQUE (secret_hash),
	CONSTRAINT api_keys_revoked_by_only_when_revoked CHECK (revoked_at IS NOT NULL OR revoked_by IS NULL)
);

CREATE INDEX api_keys_list ON api_keys (tenant_id, id DESC);

CREATE TRIGGER api_keys_set_updated_at BEFORE UPDATE ON api_keys
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- A key's requests, counted by day in UTC.
CREATE TABLE api_key_uses (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL,
	api_key_id  uuid NOT NULL,
	day         date NOT NULL,
	requests    bigint NOT NULL DEFAULT 0 CHECK (requests >= 0),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT api_key_uses_key_fkey FOREIGN KEY (tenant_id, api_key_id) REFERENCES api_keys (tenant_id, id),
	CONSTRAINT api_key_uses_one_per_day UNIQUE (tenant_id, api_key_id, day)
);

CREATE TRIGGER api_key_uses_set_updated_at BEFORE UPDATE ON api_key_uses
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE api_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_keys FORCE ROW LEVEL SECURITY;
ALTER TABLE api_key_uses ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_key_uses FORCE ROW LEVEL SECURITY;

CREATE POLICY api_keys_tenant_isolation ON api_keys
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY api_key_uses_tenant_isolation ON api_key_uses
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON api_keys, api_key_uses TO writ_app;

-- A request carries a key and nothing else, so its tenant is not known
-- until the key is found. As with find_social_account (migration 00026), a
-- narrow function looks up exactly one key across tenants, through a
-- policy that applies to writ_owner only and only to the key being looked
-- up, and returns ids and the role. A key revoked or expired is not found.
CREATE POLICY api_keys_lookup ON api_keys
	FOR SELECT TO writ_owner
	USING (secret_hash = decode(NULLIF(current_setting('app.api_key_hash', true), ''), 'hex'));

-- +goose StatementBegin
CREATE FUNCTION find_api_key(p_hash bytea)
RETURNS TABLE (api_key_id uuid, tenant_id uuid, user_id uuid, role text)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_hash IS NULL OR length(p_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.api_key_hash', encode(p_hash, 'hex'), true);
	RETURN QUERY
		SELECT k.id, k.tenant_id, k.user_id, k.role FROM public.api_keys k
		WHERE k.secret_hash = p_hash AND k.revoked_at IS NULL
			AND (k.expires_at IS NULL OR k.expires_at > now());
	PERFORM set_config('app.api_key_hash', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_api_key(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_api_key(bytea) TO writ_app;

-- +goose Down
DROP FUNCTION find_api_key(bytea);
DROP TABLE api_key_uses;
DROP TABLE api_keys;
