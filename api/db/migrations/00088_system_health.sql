-- +goose Up

-- The admin panel's system health (decision 0078): background jobs,
-- which providers are configured, email bounce and complaint rates, and
-- the retention purge's runs. Platform administrators read each through
-- a function that checks them first; none of it shows what is inside a
-- workspace, and none of it names a person.

-- Retrying or cancelling a job is recorded like any other administrator
-- action. A job's id is a number, not a uuid, so a job has no target_id:
-- the job id and kind go in metadata.
ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_target_type_check;
ALTER TABLE platform_audit_log ADD CONSTRAINT platform_audit_log_target_type_check
	CHECK (target_type IN ('tenant', 'user', 'mailing', 'job'));
ALTER TABLE platform_audit_log ALTER COLUMN target_id DROP NOT NULL;
ALTER TABLE platform_audit_log ADD CONSTRAINT platform_audit_log_target_id_check
	CHECK ((target_type = 'job') = (target_id IS NULL));

-- purge_runs records each run of `purge retention`: when it started and
-- finished, how it ended, and how many rows of each kind it removed.
-- Platform-scoped. Only the purge tool writes it (as writ_owner, inside
-- database.WithPurge): it adds a row when it starts and finishes that row
-- once; nothing deletes one, and the purge never purges it. Counts only.
CREATE TABLE purge_runs (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	started_at  timestamptz NOT NULL,
	finished_at timestamptz,
	outcome     text NOT NULL DEFAULT 'running' CHECK (outcome IN ('running', 'succeeded', 'failed')),
	counts      jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(counts) = 'object'),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CHECK ((outcome = 'running') = (finished_at IS NULL))
);

CREATE INDEX purge_runs_started ON purge_runs (started_at DESC);

ALTER TABLE purge_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE purge_runs FORCE ROW LEVEL SECURITY;

CREATE POLICY purge_runs_purge ON purge_runs
	FOR ALL TO writ_owner USING (purging()) WITH CHECK (purging());
-- Platform administrators read it, as they read platform_audit_log.
CREATE POLICY purge_runs_admin_select ON purge_runs
	FOR SELECT TO writ_app USING (is_platform_admin());

GRANT SELECT ON purge_runs TO writ_app;
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON purge_runs FROM writ_app;

-- +goose StatementBegin
CREATE FUNCTION purge_runs_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	IF TG_OP = 'UPDATE' AND OLD.outcome = 'running' AND NEW.id = OLD.id AND NEW.started_at = OLD.started_at THEN
		NEW.updated_at := now();
		RETURN NEW;
	END IF;
	RAISE EXCEPTION 'a purge run is finished once and never deleted'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER purge_runs_guard
	BEFORE UPDATE OR DELETE ON purge_runs
	FOR EACH ROW EXECUTE FUNCTION purge_runs_guard();

-- worker_modes is what the background worker last said it was set up
-- with when it started: one row per name (email, malware_scanning,
-- inbound_email, error_reporting), each a short word such as "ses" or
-- "off". The API cannot see the worker's environment, so the worker
-- records it. Platform-scoped; never a key, a secret or an address.
CREATE TABLE worker_modes (
	name       text PRIMARY KEY CHECK (name ~ '^[a-z_]{1,40}$'),
	mode       text NOT NULL CHECK (mode ~ '^[a-z_-]{1,40}$'),
	started_at timestamptz NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE worker_modes ENABLE ROW LEVEL SECURITY;
ALTER TABLE worker_modes FORCE ROW LEVEL SECURITY;

CREATE POLICY worker_modes_record ON worker_modes
	FOR ALL TO writ_owner
	USING (current_setting('app.worker_modes', true) = 'on')
	WITH CHECK (current_setting('app.worker_modes', true) = 'on');
CREATE POLICY worker_modes_admin_select ON worker_modes
	FOR SELECT TO writ_app USING (is_platform_admin());

GRANT SELECT ON worker_modes TO writ_app;
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON worker_modes FROM writ_app;

-- record_worker_modes replaces the worker's modes with p_modes, an object
-- of name to mode, when it starts. Anyone the application connects as may
-- call it; the most it can do is misreport a mode.
-- +goose StatementBegin
CREATE FUNCTION record_worker_modes(p_modes jsonb) RETURNS void
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF jsonb_typeof(p_modes) <> 'object' OR (SELECT count(*) FROM jsonb_object_keys(p_modes)) > 20 THEN
		RAISE EXCEPTION 'modes must be an object of at most 20 names' USING ERRCODE = 'invalid_parameter_value';
	END IF;
	PERFORM set_config('app.worker_modes', 'on', true);
	DELETE FROM public.worker_modes;
	INSERT INTO public.worker_modes (name, mode, started_at)
	SELECT m.key, m.value, now() FROM jsonb_each_text(p_modes) m;
	PERFORM set_config('app.worker_modes', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION record_worker_modes(jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION record_worker_modes(jsonb) TO writ_app;

-- platform_worker_running is whether a worker holds River's leadership
-- now, which only a running worker does (the API's River client inserts
-- and is never started).
-- +goose StatementBegin
CREATE FUNCTION platform_worker_running() RETURNS boolean
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may ask about the worker' USING ERRCODE = 'insufficient_privilege';
	END IF;
	RETURN EXISTS (SELECT 1 FROM river.river_leader l WHERE l.expires_at > now());
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_worker_running() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_worker_running() TO writ_app;

-- platform_job_counts counts River's jobs by kind and state: every job
-- still to finish, and the finished ones since p_week, with how many of
-- those finished since p_day. Counts only: a job's arguments name
-- workspaces and records.
-- +goose StatementBegin
CREATE FUNCTION platform_job_counts(p_day timestamptz, p_week timestamptz)
RETURNS TABLE (kind text, state text, jobs bigint, last_day bigint)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may count jobs' USING ERRCODE = 'insufficient_privilege';
	END IF;
	RETURN QUERY
	SELECT j.kind, j.state::text, count(*), count(*) FILTER (WHERE j.finalized_at >= p_day)
	FROM river.river_job j
	WHERE j.finalized_at IS NULL OR j.finalized_at >= p_week
	GROUP BY j.kind, j.state
	ORDER BY j.kind, j.state::text;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_job_counts(timestamptz, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_job_counts(timestamptz, timestamptz) TO writ_app;

-- platform_jobs lists River's jobs in the states named, newest first,
-- before p_before (an id) when given: kind, state, attempts, times and
-- the workspace named by the job's tenant_id. Never the arguments or the
-- errors, which may hold what a workspace wrote.
-- +goose StatementBegin
CREATE FUNCTION platform_jobs(p_states text[], p_before bigint, p_limit integer)
RETURNS TABLE (
	id bigint, kind text, state text, attempt integer, max_attempts integer,
	tenant_id uuid, tenant_name text, created_at timestamptz, attempted_at timestamptz,
	scheduled_at timestamptz, finalized_at timestamptz
)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may list jobs' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT j.id, j.kind, j.state::text, j.attempt::integer, j.max_attempts::integer,
		t.id, t.name, j.created_at, j.attempted_at, j.scheduled_at, j.finalized_at
	FROM river.river_job j
	LEFT JOIN public.tenants t ON t.id = CASE
		WHEN j.args->>'tenant_id' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
		THEN (j.args->>'tenant_id')::uuid END
	WHERE j.state::text = ANY (p_states)
		AND (p_before IS NULL OR j.id < p_before)
	ORDER BY j.id DESC
	LIMIT p_limit;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_jobs(text[], bigint, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_jobs(text[], bigint, integer) TO writ_app;

-- platform_job is one job, as platform_jobs lists it, locked for an
-- administrator about to retry or cancel it.
-- +goose StatementBegin
CREATE FUNCTION platform_job(p_id bigint)
RETURNS TABLE (id bigint, kind text, state text, tenant_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may change a job' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	SELECT j.id, j.kind, j.state::text, t.id
	FROM river.river_job j
	LEFT JOIN public.tenants t ON t.id = CASE
		WHEN j.args->>'tenant_id' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
		THEN (j.args->>'tenant_id')::uuid END
	WHERE j.id = p_id
	FOR UPDATE OF j;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_job(bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_job(bigint) TO writ_app;

-- The email health counts read every workspace's sends, so the
-- function's owner may read them while it scans.
CREATE POLICY mailing_recipients_platform_scan ON mailing_recipients
	FOR SELECT TO writ_owner USING (current_setting('app.platform_scan', true) = 'on');
CREATE POLICY automatic_sends_platform_scan ON automatic_sends
	FOR SELECT TO writ_owner USING (current_setting('app.platform_scan', true) = 'on');

-- platform_email_health counts, per workspace, the emails sent since
-- p_month (mailings and automatic messages) and how many of those
-- bounced or drew a complaint, with the same since p_week. Workspaces
-- that sent nothing are left out. Counts only, never an address.
-- +goose StatementBegin
CREATE FUNCTION platform_email_health(p_month timestamptz, p_week timestamptz)
RETURNS TABLE (
	tenant_id uuid, tenant_name text,
	sent_month bigint, bounced_month bigint, complained_month bigint,
	sent_week bigint, bounced_week bigint, complained_week bigint
)
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF NOT public.is_platform_admin() THEN
		RAISE EXCEPTION 'only a platform administrator may count email' USING ERRCODE = 'insufficient_privilege';
	END IF;
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY
	WITH sends AS (
		SELECT r.tenant_id, r.sent_at, r.bounced_at, r.complained_at
		FROM public.mailing_recipients r WHERE r.sent_at >= p_month
		UNION ALL
		SELECT a.tenant_id, a.sent_at, a.bounced_at, a.complained_at
		FROM public.automatic_sends a WHERE a.sent_at >= p_month
	)
	SELECT s.tenant_id, t.name,
		count(*), count(s.bounced_at), count(s.complained_at),
		count(*) FILTER (WHERE s.sent_at >= p_week),
		count(s.bounced_at) FILTER (WHERE s.sent_at >= p_week),
		count(s.complained_at) FILTER (WHERE s.sent_at >= p_week)
	FROM sends s
	JOIN public.tenants t ON t.id = s.tenant_id
	GROUP BY s.tenant_id, t.name
	ORDER BY s.tenant_id;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_email_health(timestamptz, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_email_health(timestamptz, timestamptz) TO writ_app;

-- +goose Down
DROP FUNCTION platform_email_health(timestamptz, timestamptz);
DROP POLICY automatic_sends_platform_scan ON automatic_sends;
DROP POLICY mailing_recipients_platform_scan ON mailing_recipients;
DROP FUNCTION platform_job(bigint);
DROP FUNCTION platform_jobs(text[], bigint, integer);
DROP FUNCTION platform_job_counts(timestamptz, timestamptz);
DROP FUNCTION platform_worker_running();
DROP FUNCTION record_worker_modes(jsonb);
DROP TABLE worker_modes;
DROP TABLE purge_runs;
DROP FUNCTION purge_runs_guard();
ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_target_id_check;
ALTER TABLE platform_audit_log ALTER COLUMN target_id SET NOT NULL;
ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_target_type_check;
ALTER TABLE platform_audit_log ADD CONSTRAINT platform_audit_log_target_type_check
	CHECK (target_type IN ('tenant', 'user', 'mailing'));
