-- +goose Up

-- The purge tool (api/cmd/purge, docs/decisions/0021) removes data for
-- good: one person, when they ask to be erased, and whatever has been
-- kept longer than the retention periods. Everything else in Writ only
-- marks rows deleted.
--
-- It connects as writ_owner and sets app.purging to 'on' for its
-- transaction (database.WithPurge). Only then may the append-only tables
-- lose rows, and only then does the tool see every tenant and every
-- user's security events. writ_app has no DELETE privilege on any table
-- here and gains none; the setting does nothing for it, because purging()
-- also requires the session itself to be writ_owner, which a SECURITY
-- DEFINER function called by writ_app is not.

-- +goose StatementBegin
CREATE FUNCTION purging() RETURNS boolean
LANGUAGE sql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT session_user = 'writ_owner'
		AND current_user = 'writ_owner'
		AND coalesce(current_setting('app.purging', true), '') = 'on'
$$;
-- +goose StatementEnd

-- The append-only tables refuse UPDATE and TRUNCATE from everyone, as
-- before, and DELETE from everyone but the purge tool.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	IF TG_OP = 'DELETE' AND public.purging() THEN
		RETURN OLD;
	END IF;
	RAISE EXCEPTION 'audit_log is append-only'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION security_events_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	IF TG_OP = 'DELETE' AND public.purging() THEN
		RETURN OLD;
	END IF;
	RAISE EXCEPTION 'security_events is append-only'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

-- Deleting from the tables whose policies allow only SELECT and INSERT.
-- The tenant ones stay inside the transaction's tenant.
CREATE POLICY audit_log_purge ON audit_log
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());
CREATE POLICY case_events_purge ON case_events
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());
CREATE POLICY consent_events_purge ON consent_events
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());
CREATE POLICY security_events_purge_select ON security_events
	FOR SELECT TO writ_owner USING (purging());
CREATE POLICY security_events_purge_delete ON security_events
	FOR DELETE TO writ_owner USING (purging());

-- The tool goes through the tenants one at a time, so it lists them all.
CREATE POLICY tenants_purge_select ON tenants
	FOR SELECT TO writ_owner USING (purging());

-- An import's file and preview are personal data that is not needed once
-- the import is finished or abandoned. The purge tool removes them 30
-- days after the import last changed, and at once when a person is
-- erased. An import that had not been committed is then `expired`.
ALTER TABLE imports DROP CONSTRAINT imports_status_check;
ALTER TABLE imports ADD CONSTRAINT imports_status_check
	CHECK (status IN ('uploaded', 'checked', 'committing', 'committed', 'undone', 'failed', 'expired'));
ALTER TABLE imports ALTER COLUMN file DROP NOT NULL;
ALTER TABLE imports ADD CONSTRAINT imports_file_while_needed
	CHECK (file IS NOT NULL OR status IN ('committed', 'undone', 'failed', 'expired'));

-- +goose Down
-- Fails once a file has been removed.
ALTER TABLE imports DROP CONSTRAINT imports_file_while_needed;
ALTER TABLE imports ALTER COLUMN file SET NOT NULL;
ALTER TABLE imports DROP CONSTRAINT imports_status_check;
ALTER TABLE imports ADD CONSTRAINT imports_status_check
	CHECK (status IN ('uploaded', 'checked', 'committing', 'committed', 'undone', 'failed'));

DROP POLICY tenants_purge_select ON tenants;
DROP POLICY security_events_purge_delete ON security_events;
DROP POLICY security_events_purge_select ON security_events;
DROP POLICY consent_events_purge ON consent_events;
DROP POLICY case_events_purge ON case_events;
DROP POLICY audit_log_purge ON audit_log;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION security_events_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'security_events is append-only'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'audit_log is append-only'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

DROP FUNCTION purging();
