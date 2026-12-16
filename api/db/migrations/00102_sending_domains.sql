-- +goose Up

-- A workspace's own sending domain (decision 0091): once SES reports its
-- DKIM records verified, the workspace's mailings, automatic emails and
-- confirmations go from local_part@domain instead of Writ's address. The
-- worker makes the SES identity, checks it and removes it; the API only
-- writes what the team asked for. A domain is not personal data.
CREATE TABLE sending_domains (
	id               uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id        uuid NOT NULL REFERENCES tenants (id),
	-- Lower-case, without a trailing dot.
	domain           text NOT NULL CHECK (
		length(domain) <= 253
		AND domain ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
	),
	local_part       text NOT NULL CHECK (
		length(local_part) <= 64
		AND local_part ~ '^[a-z0-9]([a-z0-9._+-]*[a-z0-9])?$'
		AND position('..' IN local_part) = 0
	),
	status           text NOT NULL CHECK (status IN ('preparing', 'pending', 'verified', 'broken', 'failed')),
	failure          text CHECK (failure IN ('expired', 'unavailable', 'rejected')),
	-- Writ made the SES identity, so Writ deletes it. False when SES
	-- already had one (another environment's, or Writ's own).
	identity_made    boolean NOT NULL DEFAULT false,
	dkim_tokens      text[] NOT NULL DEFAULT '{}' CHECK (cardinality(dkim_tokens) <= 3),
	-- The MX host of the custom MAIL FROM domain, for the region SES is in.
	mail_from_mx     text CHECK (length(mail_from_mx) <= 253),
	dkim_status      text CHECK (dkim_status IN ('pending', 'success', 'failed', 'temporary_failure', 'not_started')),
	mail_from_status text CHECK (mail_from_status IN ('pending', 'success', 'failed', 'temporary_failure')),
	-- The DMARC record found in DNS, as found.
	dmarc            text CHECK (length(dmarc) <= 1000),
	verified_at      timestamptz,
	-- A pending domain lapses then.
	expires_at       timestamptz,
	last_checked_at  timestamptz,
	created_by       uuid NOT NULL REFERENCES users (id),
	deleted_at       timestamptz,
	created_at       timestamptz NOT NULL DEFAULT now(),
	updated_at       timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT sending_domains_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT sending_domains_failed_why CHECK ((status = 'failed') = (failure IS NOT NULL)),
	CONSTRAINT sending_domains_pending_ends CHECK (status <> 'pending' OR expires_at IS NOT NULL),
	CONSTRAINT sending_domains_verified_when CHECK (status NOT IN ('verified', 'broken') OR verified_at IS NOT NULL)
);

-- One domain per workspace, and a domain in one workspace at a time. The
-- second index is over every workspace: row-level security does not hide
-- a unique violation, which is what makes a claimed domain unavailable
-- to others. A failed claim holds nothing.
CREATE UNIQUE INDEX sending_domains_one_per_workspace ON sending_domains (tenant_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX sending_domains_domain_taken ON sending_domains (domain) WHERE deleted_at IS NULL AND status <> 'failed';
CREATE INDEX sending_domains_deleted ON sending_domains (tenant_id, deleted_at) WHERE deleted_at IS NOT NULL;

CREATE TRIGGER sending_domains_set_updated_at BEFORE UPDATE ON sending_domains
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE sending_domains ENABLE ROW LEVEL SECURITY;
ALTER TABLE sending_domains FORCE ROW LEVEL SECURITY;

CREATE POLICY sending_domains_tenant_isolation ON sending_domains
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON sending_domains TO writ_app;

CREATE POLICY sending_domains_purge ON sending_domains
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- The worker's check finds the domains to look at in every workspace,
-- ids only, as tenants_on_trial does for trials.
CREATE POLICY sending_domains_scan ON sending_domains
	FOR SELECT TO writ_owner
	USING (current_setting('app.domain_scan', true) = 'on');

-- +goose StatementBegin
CREATE FUNCTION sending_domains_due(verified_before timestamptz)
RETURNS TABLE (tenant_id uuid, id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	PERFORM set_config('app.domain_scan', 'on', true);
	RETURN QUERY
		SELECT d.tenant_id, d.id FROM public.sending_domains d
		WHERE d.deleted_at IS NULL
		  AND (d.status IN ('pending', 'broken')
		       OR (d.status = 'verified' AND (d.last_checked_at IS NULL OR d.last_checked_at < verified_before)))
		ORDER BY d.id;
	PERFORM set_config('app.domain_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION sending_domains_due(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION sending_domains_due(timestamptz) TO writ_app;

-- Owners and admins are told once when a verified domain breaks.
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach', 'suspension', 'mailbox', 'sending_domain'));

-- +goose Down

DELETE FROM automatic_sends WHERE kind = 'sending_domain';
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach', 'suspension', 'mailbox'));
DROP FUNCTION sending_domains_due(timestamptz);
DROP TABLE sending_domains;
