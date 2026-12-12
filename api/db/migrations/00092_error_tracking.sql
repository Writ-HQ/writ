-- +goose Up

-- Error tracking inside Writ (decision 0080): what errreport sends to the
-- error tracker is also kept here, grouped, for the admin panel. Never an
-- error's own text, a request or a body: the error's type, the summary
-- errreport knows to be safe, the stack's functions and lines, where it
-- happened (route or job kind) and the ids of the workspace and account.
-- Platform-scoped: platform administrators read it; writes go only
-- through record_error.

-- error_groups is one row per fingerprint (a hash of the program, level,
-- type, summary, route, job kind and the stack's functions). A resolved
-- group opens again when it happens again.
CREATE TABLE error_groups (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	fingerprint   bytea NOT NULL UNIQUE CHECK (length(fingerprint) = 32),
	service       text NOT NULL CHECK (service IN ('api', 'worker', 'web')),
	level         text NOT NULL CHECK (level IN ('error', 'panic')),
	error_type    text NOT NULL CHECK (length(error_type) BETWEEN 1 AND 200),
	summary       text NOT NULL DEFAULT '' CHECK (length(summary) <= 200),
	route         text NOT NULL DEFAULT '' CHECK (length(route) <= 300),
	job_kind      text NOT NULL DEFAULT '' CHECK (length(job_kind) <= 100),
	status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'ignored')),
	occurrences   bigint NOT NULL DEFAULT 1 CHECK (occurrences > 0),
	first_seen_at timestamptz NOT NULL DEFAULT now(),
	last_seen_at  timestamptz NOT NULL DEFAULT now(),
	-- reopened_at is when a resolved group last happened again, and
	-- alerted_at when platform administrators were last emailed about it.
	reopened_at   timestamptz,
	alerted_at    timestamptz,
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX error_groups_last_seen ON error_groups (last_seen_at DESC, id DESC);

-- error_events is each occurrence kept: at most 100 a group in an hour,
-- so a storm cannot fill the database (occurrences still counts them
-- all). The retention purge removes them after 90 days.
CREATE TABLE error_events (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	group_id    uuid NOT NULL REFERENCES error_groups (id),
	occurred_at timestamptz NOT NULL DEFAULT now(),
	release     text NOT NULL DEFAULT '' CHECK (length(release) <= 100),
	environment text NOT NULL DEFAULT '' CHECK (length(environment) <= 40),
	request_id  text NOT NULL DEFAULT '' CHECK (length(request_id) <= 100),
	status_code integer CHECK (status_code IS NULL OR status_code BETWEEN 100 AND 599),
	tenant_id   uuid,
	user_id     uuid,
	-- The stack, outermost first: [{"function", "file", "line"}], at most 50.
	frames      jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(frames) = 'array' AND jsonb_array_length(frames) <= 50),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX error_events_group ON error_events (group_id, occurred_at DESC);
CREATE INDEX error_events_occurred ON error_events (occurred_at);

ALTER TABLE error_groups ENABLE ROW LEVEL SECURITY;
ALTER TABLE error_groups FORCE ROW LEVEL SECURITY;
ALTER TABLE error_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE error_events FORCE ROW LEVEL SECURITY;

-- Platform administrators read both and change a group's status, nothing
-- else.
CREATE POLICY error_groups_admin_select ON error_groups
	FOR SELECT TO writ_app USING (is_platform_admin());
CREATE POLICY error_groups_admin_update ON error_groups
	FOR UPDATE TO writ_app USING (is_platform_admin()) WITH CHECK (is_platform_admin());
CREATE POLICY error_events_admin_select ON error_events
	FOR SELECT TO writ_app USING (is_platform_admin());

GRANT SELECT ON error_groups, error_events TO writ_app;
GRANT UPDATE (status, updated_at) ON error_groups TO writ_app;
REVOKE INSERT, DELETE, TRUNCATE ON error_groups, error_events FROM writ_app;

-- record_error, as their owner, and the purge write them.
CREATE POLICY error_groups_record ON error_groups
	FOR ALL TO writ_owner
	USING (current_setting('app.error_record', true) = 'on' OR purging())
	WITH CHECK (current_setting('app.error_record', true) = 'on' OR purging());
CREATE POLICY error_events_record ON error_events
	FOR ALL TO writ_owner
	USING (current_setting('app.error_record', true) = 'on' OR purging())
	WITH CHECK (current_setting('app.error_record', true) = 'on' OR purging());

-- Events are never changed, and only the purge deletes either.
-- +goose StatementBegin
CREATE FUNCTION error_tracking_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	IF TG_OP = 'DELETE' AND public.purging() THEN
		RETURN OLD;
	END IF;
	RAISE EXCEPTION '% rows are not changed or deleted', TG_TABLE_NAME
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER error_events_guard
	BEFORE UPDATE OR DELETE ON error_events
	FOR EACH ROW EXECUTE FUNCTION error_tracking_guard();
CREATE TRIGGER error_groups_no_delete
	BEFORE DELETE ON error_groups
	FOR EACH ROW EXECUTE FUNCTION error_tracking_guard();

-- record_error records one occurrence: it adds the group or counts it
-- again (opening a resolved one), and keeps the occurrence unless the
-- group already kept 100 in the last hour. The API, the worker and the
-- web app's reports (through the API) call it; the most a caller can do
-- is record a made-up error.
-- +goose StatementBegin
CREATE FUNCTION record_error(
	p_fingerprint bytea, p_service text, p_level text, p_type text, p_summary text,
	p_route text, p_job_kind text, p_release text, p_environment text, p_request_id text,
	p_status integer, p_tenant uuid, p_user uuid, p_frames jsonb
) RETURNS uuid
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	gid uuid;
	recent bigint;
BEGIN
	PERFORM set_config('app.error_record', 'on', true);
	INSERT INTO public.error_groups AS g (fingerprint, service, level, error_type, summary, route, job_kind)
	VALUES (p_fingerprint, p_service, p_level, p_type, coalesce(p_summary, ''), coalesce(p_route, ''), coalesce(p_job_kind, ''))
	ON CONFLICT (fingerprint) DO UPDATE
		SET occurrences = g.occurrences + 1,
			last_seen_at = now(),
			status = CASE WHEN g.status = 'resolved' THEN 'open' ELSE g.status END,
			reopened_at = CASE WHEN g.status = 'resolved' THEN now() ELSE g.reopened_at END,
			updated_at = now()
	RETURNING g.id INTO gid;
	SELECT count(*) INTO recent FROM public.error_events e
	WHERE e.group_id = gid AND e.occurred_at > now() - interval '1 hour';
	IF recent < 100 THEN
		INSERT INTO public.error_events (group_id, release, environment, request_id, status_code, tenant_id, user_id, frames)
		VALUES (gid, coalesce(p_release, ''), coalesce(p_environment, ''), coalesce(p_request_id, ''), p_status,
			p_tenant, p_user, coalesce(p_frames, '[]'::jsonb));
	END IF;
	PERFORM set_config('app.error_record', '', true);
	RETURN gid;
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION record_error(bytea, text, text, text, text, text, text, text, text, text, integer, uuid, uuid, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION record_error(bytea, text, text, text, text, text, text, text, text, text, integer, uuid, uuid, jsonb) TO writ_app;

-- take_error_alerts is the alert job's: it marks every open group that
-- is new, or was reopened since its last alert, as alerted and returns
-- them, so each is emailed about once. An ignored group never is.
-- +goose StatementBegin
CREATE FUNCTION take_error_alerts()
RETURNS TABLE (
	id uuid, service text, level text, error_type text, summary text, route text, job_kind text,
	occurrences bigint, last_seen_at timestamptz, reopened boolean
)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	PERFORM set_config('app.error_record', 'on', true);
	RETURN QUERY
	WITH due AS (
		SELECT d.id, d.alerted_at IS NOT NULL AS reopened
		FROM public.error_groups d
		WHERE d.status = 'open' AND (d.alerted_at IS NULL OR d.reopened_at > d.alerted_at)
		FOR UPDATE SKIP LOCKED
	)
	UPDATE public.error_groups g SET alerted_at = now()
	FROM due WHERE g.id = due.id
	RETURNING g.id, g.service, g.level, g.error_type, g.summary, g.route, g.job_kind,
		g.occurrences, g.last_seen_at, due.reopened;
	PERFORM set_config('app.error_record', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION take_error_alerts() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION take_error_alerts() TO writ_app;

-- platform_admin_ids is who the alerts go to: platform administrators
-- whose accounts are neither locked nor closed. Ids only: the alert job
-- reads each one's address as that person (database.WithUser).
-- +goose StatementBegin
CREATE FUNCTION platform_admin_ids()
RETURNS SETOF uuid
LANGUAGE plpgsql STABLE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	PERFORM set_config('app.platform_scan', 'on', true);
	RETURN QUERY SELECT u.id FROM public.users u
		WHERE u.platform_admin AND u.disabled_at IS NULL AND u.closed_at IS NULL
		ORDER BY u.id;
	PERFORM set_config('app.platform_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION platform_admin_ids() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_admin_ids() TO writ_app;

-- Changing a group's status is recorded in the admin activity.
ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_target_type_check;
ALTER TABLE platform_audit_log ADD CONSTRAINT platform_audit_log_target_type_check
	CHECK (target_type IN ('tenant', 'user', 'mailing', 'job', 'error'));

-- +goose Down
ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_target_type_check;
ALTER TABLE platform_audit_log ADD CONSTRAINT platform_audit_log_target_type_check
	CHECK (target_type IN ('tenant', 'user', 'mailing', 'job'));
DROP FUNCTION platform_admin_ids();
DROP FUNCTION take_error_alerts();
DROP FUNCTION record_error(bytea, text, text, text, text, text, text, text, text, text, integer, uuid, uuid, jsonb);
DROP TABLE error_events;
DROP TABLE error_groups;
DROP FUNCTION error_tracking_guard();
