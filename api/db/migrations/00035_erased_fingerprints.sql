-- +goose Up

-- Fingerprints of the email addresses and phone numbers of people erased
-- on request (decision 0021, follow-up), so that a later import or a
-- restore cannot add them back. Owned by the contacts module.
--
-- A fingerprint is HMAC-SHA256, under ERASURE_KEY, of a versioned label
-- (writ-erased-v2), the tenant's id, the kind and the normalised value
-- (contacts.ErasureKey.fingerprint). The key is configuration, never in
-- the database, so a copy of the database cannot be used to test guessed
-- addresses or numbers against it; the value itself is never kept. Rows
-- are written only by the purge tool, as writ_owner, while erasing, and
-- are never changed or removed: they are the record that the person
-- asked to be forgotten.
--
-- Numbered 00035 to follow 00034 (invitation emails).

CREATE TABLE erased_fingerprints (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	kind        text NOT NULL CHECK (kind IN ('email', 'phone')),
	fingerprint bytea NOT NULL CHECK (length(fingerprint) = 32),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT erased_fingerprints_once UNIQUE (tenant_id, kind, fingerprint)
);

CREATE TRIGGER erased_fingerprints_set_updated_at BEFORE UPDATE ON erased_fingerprints
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE erased_fingerprints ENABLE ROW LEVEL SECURITY;
ALTER TABLE erased_fingerprints FORCE ROW LEVEL SECURITY;

-- Imports read them, in their tenant.
CREATE POLICY erased_fingerprints_tenant_select ON erased_fingerprints
	FOR SELECT USING (tenant_id = current_tenant_id());

-- Only the purge tool adds them, in the tenant it is erasing in.
CREATE POLICY erased_fingerprints_purge_insert ON erased_fingerprints
	FOR INSERT TO writ_owner WITH CHECK (tenant_id = current_tenant_id() AND purging());

GRANT SELECT ON erased_fingerprints TO writ_app;

-- +goose Down
DROP TABLE erased_fingerprints;
