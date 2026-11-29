-- +goose Up

-- Owned by the tenants module. An invitation to join a tenant's team, sent
-- to an email address (docs/decisions/0010).
--
-- The invitation is a link with a random token. Only a SHA-256 hash of the
-- token is stored, so this table cannot be used to accept anything. The
-- person accepts it signed in, and only when the identity provider has
-- verified that the address is theirs.
--
-- An invitation is pending until it is accepted, revoked or past
-- expires_at. Those states are its record: rows are never deleted, so
-- there is no deleted_at.
CREATE TABLE invitations (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	-- As typed, trimmed. Compared without regard to case.
	email       text NOT NULL CHECK (length(email) BETWEEN 3 AND 320 AND email = btrim(email)),
	role        text NOT NULL CHECK (role IN ('owner', 'admin', 'staff', 'volunteer')),
	token_hash  bytea NOT NULL CHECK (length(token_hash) = 32),
	invited_by  uuid NOT NULL REFERENCES users (id),
	expires_at  timestamptz NOT NULL,
	accepted_at timestamptz,
	accepted_by uuid REFERENCES users (id),
	revoked_at  timestamptz,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT invitations_token_hash_key UNIQUE (token_hash),
	CONSTRAINT invitations_accepted_by_whom CHECK ((accepted_at IS NULL) = (accepted_by IS NULL)),
	CONSTRAINT invitations_accepted_or_revoked CHECK (accepted_at IS NULL OR revoked_at IS NULL)
);

-- At most one open invitation per address in each tenant: inviting the
-- same address again revokes the earlier one first. Expired invitations
-- that were never revoked count as open here, so they are revoked too.
CREATE UNIQUE INDEX invitations_open_email_key ON invitations (tenant_id, lower(email))
	WHERE accepted_at IS NULL AND revoked_at IS NULL;

CREATE TRIGGER invitations_set_updated_at
	BEFORE UPDATE ON invitations
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE invitations FORCE ROW LEVEL SECURITY;

CREATE POLICY invitations_tenant_isolation ON invitations
	USING (tenant_id = current_tenant_id())
	WITH CHECK (tenant_id = current_tenant_id());

-- The invited person, signed in but not yet a member, sees the pending
-- invitations sent to their own verified address, and nothing else. Read
-- only. users.email holds only addresses the identity provider verified
-- (decision 0004); the subquery runs under the users policies, which show
-- a user their own row.
CREATE POLICY invitations_invitee_select ON invitations
	FOR SELECT USING (
		accepted_at IS NULL
		AND revoked_at IS NULL
		AND expires_at > now()
		AND lower(email) = (SELECT lower(u.email) FROM users u WHERE u.id = current_user_id())
	);

-- And the tenant that invited them, so that they can see its name before
-- accepting (the gap decision 0002 noted). The subquery runs under the
-- invitations policies, so it finds only the person's own pending
-- invitations; the conditions are written out anyway, as in
-- tenants_member_select. Policies read in one direction only: tenants
-- read invitations, invitations read users, users read memberships, and
-- memberships read nothing.
CREATE POLICY tenants_invitee_select ON tenants
	FOR SELECT USING (
		EXISTS (
			SELECT 1 FROM invitations i
			WHERE i.tenant_id = tenants.id
			  AND i.accepted_at IS NULL
			  AND i.revoked_at IS NULL
			  AND i.expires_at > now()
			  AND lower(i.email) = (SELECT lower(u.email) FROM users u WHERE u.id = current_user_id())
		)
	);

-- No DELETE: invitations are revoked, not deleted.
GRANT SELECT, INSERT, UPDATE ON invitations TO writ_app;

-- +goose Down
DROP POLICY tenants_invitee_select ON tenants;
DROP TABLE invitations;
