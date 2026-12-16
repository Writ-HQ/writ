-- +goose Up

-- Owned by the mailboxes module (decision 0086): the mailbox a team member
-- connected to send from, one per person per workspace. Tenant-scoped and
-- under forced row-level security; the module's queries name the user
-- too, since nobody sees or sends from another person's mailbox.
--
-- writ_app may not DELETE: disconnecting blanks the password and sets
-- deleted_at, and the retention purge removes the row after 30 days.

CREATE TABLE mailboxes (
	id                    uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id             uuid NOT NULL REFERENCES tenants (id),
	user_id               uuid NOT NULL REFERENCES users (id),
	address               text NOT NULL CHECK (length(address) BETWEEN 3 AND 254 AND address !~ '[[:space:][:cntrl:]]'),
	display_name          text NOT NULL CHECK (length(display_name) <= 100 AND display_name !~ '[[:cntrl:]]'),
	host                  text NOT NULL CHECK (length(host) BETWEEN 1 AND 253 AND host ~ '^[a-z0-9.-]+$'),
	port                  integer NOT NULL CHECK (port IN (465, 587)),
	username              text NOT NULL CHECK (length(username) BETWEEN 1 AND 254 AND username !~ '[[:cntrl:]]'),
	-- The password, sealed with MAILBOX_SECRET_KEY (AES-GCM, bound to the
	-- tenant and the mailbox), so the database alone cannot sign in. Null
	-- once disconnected.
	password_sealed       bytea,
	verified_at           timestamptz NOT NULL,
	needs_reconnect_since timestamptz,
	last_used_at          timestamptz,
	-- Emails sent on sent_day, on the workspace's clock, for the daily
	-- limit.
	sent_day              date,
	sent_count            integer NOT NULL DEFAULT 0 CHECK (sent_count >= 0),
	deleted_at            timestamptz,
	created_at            timestamptz NOT NULL DEFAULT now(),
	updated_at            timestamptz NOT NULL DEFAULT now(),
	CHECK ((deleted_at IS NULL) = (password_sealed IS NOT NULL))
);

CREATE UNIQUE INDEX mailboxes_one_per_person ON mailboxes (tenant_id, user_id) WHERE deleted_at IS NULL;
CREATE INDEX mailboxes_deleted ON mailboxes (tenant_id, deleted_at) WHERE deleted_at IS NOT NULL;

CREATE TRIGGER mailboxes_set_updated_at BEFORE UPDATE ON mailboxes
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE mailboxes ENABLE ROW LEVEL SECURITY;
ALTER TABLE mailboxes FORCE ROW LEVEL SECURITY;

CREATE POLICY mailboxes_tenant_isolation ON mailboxes
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON mailboxes TO writ_app;

CREATE POLICY mailboxes_purge ON mailboxes
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- Writ's email telling a person that their mailbox needs connecting again
-- is an automatic send of kind mailbox, at most once each time it stops
-- working.
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach', 'suspension', 'mailbox'));

-- +goose Down
DELETE FROM automatic_sends WHERE kind = 'mailbox';
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach', 'suspension'));
DROP TABLE mailboxes;
