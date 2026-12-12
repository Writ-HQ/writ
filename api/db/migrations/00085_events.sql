-- +goose Up

-- Owned by the events module, package gatherings (decision 0071):
-- events and who is coming to them. Both tables are tenant-scoped, under
-- forced row-level security, and writ_app may not DELETE from them: an
-- event is deleted (deleted_at) or cancelled, and an RSVP is cancelled.
-- Only the purge tool deletes rows. What a stranger typed into an event's
-- page is personal data: never log it.

-- An event: what, where (a place, an online link or both) and when, how
-- many people may come (capacity; null for no limit), and whether the
-- public may RSVP on its page (/events/<public_key>).
CREATE TABLE events (
	id             uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id      uuid NOT NULL REFERENCES tenants (id),
	title_en       text CHECK (length(title_en) BETWEEN 1 AND 200 AND title_en = btrim(title_en) AND title_en !~ '[[:cntrl:]]'),
	title_fr       text CHECK (length(title_fr) BETWEEN 1 AND 200 AND title_fr = btrim(title_fr) AND title_fr !~ '[[:cntrl:]]'),
	description_en text NOT NULL DEFAULT '' CHECK (length(description_en) <= 8000),
	description_fr text NOT NULL DEFAULT '' CHECK (length(description_fr) <= 8000),
	place          text NOT NULL DEFAULT '' CHECK (length(place) <= 300 AND place !~ '[[:cntrl:]]'),
	online_url     text NOT NULL DEFAULT '' CHECK (length(online_url) <= 500 AND (online_url = '' OR online_url ~ '^https://[^[:space:][:cntrl:]]+$')),
	starts_at      timestamptz NOT NULL,
	ends_at        timestamptz NOT NULL,
	capacity       integer CHECK (capacity BETWEEN 1 AND 100000),
	public         boolean NOT NULL DEFAULT false,
	public_key     text NOT NULL UNIQUE CHECK (public_key ~ '^[a-z0-9]{12}$'),
	cancelled_at   timestamptz,
	cancelled_by   uuid REFERENCES users (id),
	created_by     uuid REFERENCES users (id),
	deleted_at     timestamptz,
	created_at     timestamptz NOT NULL DEFAULT now(),
	updated_at     timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT events_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT events_titled CHECK (title_en IS NOT NULL OR title_fr IS NOT NULL),
	CONSTRAINT events_times_sensible CHECK (ends_at > starts_at AND ends_at <= starts_at + interval '7 days'),
	CONSTRAINT events_cancelled_by_only_when_cancelled CHECK (cancelled_by IS NULL OR cancelled_at IS NOT NULL)
);

CREATE INDEX events_list ON events (tenant_id, starts_at, id) WHERE deleted_at IS NULL;
CREATE INDEX events_deleted ON events (deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX events_reminders ON events (starts_at) WHERE deleted_at IS NULL AND cancelled_at IS NULL;

-- Someone's answer to an event.
--   pending:    asked on the page; waiting for the link in their email to
--               be followed. It holds no place, and keeps what they typed.
--   going:      has a place.
--   waitlisted: confirmed, but the event was full; queued_at orders the
--               waitlist.
--   cancelled, attended, no_show.
-- Going, attended and no_show take a place.
CREATE TABLE event_rsvps (
	id                uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id         uuid NOT NULL REFERENCES tenants (id),
	event_id          uuid NOT NULL,
	person_id         uuid,
	status            text NOT NULL CHECK (status IN ('pending', 'going', 'waitlisted', 'cancelled', 'attended', 'no_show')),
	source            text NOT NULL CHECK (source IN ('team', 'public')),
	language          text CHECK (language IN ('en', 'fr')),
	first_name        text CHECK (length(first_name) BETWEEN 1 AND 100),
	last_name         text CHECK (length(last_name) <= 100),
	email             text CHECK (length(email) BETWEEN 3 AND 254),
	keep_informed     boolean NOT NULL DEFAULT false,
	token_hash        bytea UNIQUE CHECK (length(token_hash) = 32),
	link_sent_at      timestamptz,
	pending_until     timestamptz,
	added_by          uuid REFERENCES users (id),
	confirmed_at      timestamptz,
	queued_at         timestamptz,
	promoted_at       timestamptz,
	reminded_at       timestamptz,
	status_changed_by uuid REFERENCES users (id),
	status_changed_at timestamptz,
	created_at        timestamptz NOT NULL DEFAULT now(),
	updated_at        timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT event_rsvps_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT event_rsvps_event_fkey FOREIGN KEY (tenant_id, event_id) REFERENCES events (tenant_id, id),
	CONSTRAINT event_rsvps_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT event_rsvps_pending_has_details CHECK (status <> 'pending' OR (
		person_id IS NULL AND source = 'public' AND language IS NOT NULL AND first_name IS NOT NULL
		AND last_name IS NOT NULL AND email IS NOT NULL AND pending_until IS NOT NULL)),
	CONSTRAINT event_rsvps_others_cleared CHECK (status = 'pending' OR (
		person_id IS NOT NULL AND first_name IS NULL AND last_name IS NULL AND email IS NULL)),
	CONSTRAINT event_rsvps_waitlisted_queued CHECK (status <> 'waitlisted' OR queued_at IS NOT NULL)
);

-- One live answer per person and event, however many times they ask.
CREATE UNIQUE INDEX event_rsvps_one_per_person ON event_rsvps (tenant_id, event_id, person_id)
	WHERE person_id IS NOT NULL AND status NOT IN ('pending', 'cancelled');
CREATE INDEX event_rsvps_event ON event_rsvps (event_id, created_at, id);
CREATE INDEX event_rsvps_waitlist ON event_rsvps (event_id, queued_at, id) WHERE status = 'waitlisted';
CREATE INDEX event_rsvps_person ON event_rsvps (person_id);
CREATE INDEX event_rsvps_pending ON event_rsvps (event_id, lower(email)) WHERE status = 'pending';

CREATE TRIGGER events_set_updated_at BEFORE UPDATE ON events
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER event_rsvps_set_updated_at BEFORE UPDATE ON event_rsvps
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE events ENABLE ROW LEVEL SECURITY;
ALTER TABLE events FORCE ROW LEVEL SECURITY;
ALTER TABLE event_rsvps ENABLE ROW LEVEL SECURITY;
ALTER TABLE event_rsvps FORCE ROW LEVEL SECURITY;

CREATE POLICY events_tenant_isolation ON events
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY event_rsvps_tenant_isolation ON event_rsvps
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON events, event_rsvps TO writ_app;

-- An event's page and a confirmation link carry a key or a token and
-- nothing else, so the tenant is not known until it is found. As for
-- shifts (migration 00069), two narrow functions look up exactly one key
-- or token across tenants, through policies that apply to writ_owner only
-- and only to the value being looked up, and return ids.
CREATE POLICY events_public_lookup ON events
	FOR SELECT TO writ_owner
	USING (public_key = NULLIF(current_setting('app.event_key', true), ''));
CREATE POLICY event_rsvps_token_lookup ON event_rsvps
	FOR SELECT TO writ_owner
	USING (token_hash = decode(NULLIF(current_setting('app.event_rsvp_token_hash', true), ''), 'hex'));

-- The hourly reminder scan finds the events starting soon before it
-- knows any tenant: this function says only which events start in the
-- window, and in which tenant.
CREATE POLICY events_reminder_scan ON events
	FOR SELECT TO writ_owner
	USING (current_setting('app.event_reminder_scan', true) = 'on');

-- +goose StatementBegin
CREATE FUNCTION find_event(p_key text)
RETURNS TABLE (tenant_id uuid, event_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_key IS NULL OR p_key !~ '^[a-z0-9]{12}$' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.event_key', p_key, true);
	RETURN QUERY
		SELECT e.tenant_id, e.id FROM public.events e
		WHERE e.public_key = p_key AND e.public AND e.deleted_at IS NULL;
	PERFORM set_config('app.event_key', '', true);
END
$$;

CREATE FUNCTION find_event_rsvp(p_token_hash bytea)
RETURNS TABLE (tenant_id uuid, rsvp_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_token_hash IS NULL OR length(p_token_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.event_rsvp_token_hash', encode(p_token_hash, 'hex'), true);
	RETURN QUERY
		SELECT r.tenant_id, r.id FROM public.event_rsvps r
		WHERE r.token_hash = p_token_hash;
	PERFORM set_config('app.event_rsvp_token_hash', '', true);
END
$$;

CREATE FUNCTION events_starting_between(p_from timestamptz, p_to timestamptz)
RETURNS TABLE (tenant_id uuid, event_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_from IS NULL OR p_to IS NULL OR p_to <= p_from OR p_to > p_from + interval '2 days' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.event_reminder_scan', 'on', true);
	RETURN QUERY
		SELECT e.tenant_id, e.id FROM public.events e
		WHERE e.starts_at > p_from AND e.starts_at <= p_to AND e.deleted_at IS NULL AND e.cancelled_at IS NULL
		ORDER BY e.starts_at, e.id;
	PERFORM set_config('app.event_reminder_scan', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_event(text) FROM PUBLIC;
REVOKE ALL ON FUNCTION find_event_rsvp(bytea) FROM PUBLIC;
REVOKE ALL ON FUNCTION events_starting_between(timestamptz, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_event(text) TO writ_app;
GRANT EXECUTE ON FUNCTION find_event_rsvp(bytea) TO writ_app;
GRANT EXECUTE ON FUNCTION events_starting_between(timestamptz, timestamptz) TO writ_app;

-- Consent given by ticking "keep me informed" on an event's page is
-- recorded as its own source. consent_events is the contacts module's;
-- only its list of sources changes.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'volunteer_shift',
	'petition', 'event', 'other'
));

-- Events get a sidebar section a workspace may show or hide, after
-- Signup forms.
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'events', 'petitions', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]);

-- +goose Down
UPDATE tenants SET sections = array_remove(sections, 'events') WHERE 'events' = ANY (sections);
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'petitions', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]);

-- Fails once consent has been recorded from an event's page.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'volunteer_shift',
	'petition', 'other'
));
DROP FUNCTION events_starting_between(timestamptz, timestamptz);
DROP FUNCTION find_event_rsvp(bytea);
DROP FUNCTION find_event(text);
DROP TABLE event_rsvps;
DROP TABLE events;
