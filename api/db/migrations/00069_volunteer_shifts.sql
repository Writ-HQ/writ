-- +goose Up

-- Owned by the shifts module (decision 0063): the skills a workspace asks
-- volunteers for, each person's skills and availability, shifts and who
-- signed up for them, and the hours volunteers gave.
--
-- All five are tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from them: skills are archived, shifts and
-- hours are deleted (deleted_at), and a sign-up is cancelled. Only the
-- purge tool deletes rows. Notes and what a stranger typed into a shift's
-- page are personal data: never log them.

-- A skill a shift may want, such as First aid or Driving, named in
-- English, French or both.
CREATE TABLE volunteer_skills (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	name_en     text CHECK (length(name_en) BETWEEN 1 AND 100 AND name_en = btrim(name_en) AND name_en !~ '[[:cntrl:]]'),
	name_fr     text CHECK (length(name_fr) BETWEEN 1 AND 100 AND name_fr = btrim(name_fr) AND name_fr !~ '[[:cntrl:]]'),
	archived_at timestamptz,
	created_by  uuid REFERENCES users (id),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT volunteer_skills_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT volunteer_skills_named CHECK (name_en IS NOT NULL OR name_fr IS NOT NULL)
);

-- A person's skills (ids of volunteer_skills, checked by the module) and
-- when they are free: slots such as mon_morning or sat_evening.
CREATE TABLE volunteer_profiles (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	person_id    uuid NOT NULL,
	skill_ids    uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(skill_ids) <= 50),
	availability text[] NOT NULL DEFAULT '{}' CHECK (
		cardinality(availability) <= 21
		AND availability <@ ARRAY[
			'mon_morning', 'mon_afternoon', 'mon_evening', 'tue_morning', 'tue_afternoon', 'tue_evening',
			'wed_morning', 'wed_afternoon', 'wed_evening', 'thu_morning', 'thu_afternoon', 'thu_evening',
			'fri_morning', 'fri_afternoon', 'fri_evening', 'sat_morning', 'sat_afternoon', 'sat_evening',
			'sun_morning', 'sun_afternoon', 'sun_evening']::text[]),
	updated_by   uuid REFERENCES users (id),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT volunteer_profiles_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT volunteer_profiles_one_per_person UNIQUE (tenant_id, person_id)
);

-- A shift: when and where, how many people it needs, the skills it
-- wants, and whether the public may sign up on its page
-- (/volunteer/<public_key>).
CREATE TABLE shifts (
	id             uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id      uuid NOT NULL REFERENCES tenants (id),
	title_en       text CHECK (length(title_en) BETWEEN 1 AND 200 AND title_en = btrim(title_en) AND title_en !~ '[[:cntrl:]]'),
	title_fr       text CHECK (length(title_fr) BETWEEN 1 AND 200 AND title_fr = btrim(title_fr) AND title_fr !~ '[[:cntrl:]]'),
	description_en text NOT NULL DEFAULT '' CHECK (length(description_en) <= 4000),
	description_fr text NOT NULL DEFAULT '' CHECK (length(description_fr) <= 4000),
	place          text NOT NULL DEFAULT '' CHECK (length(place) <= 300 AND place !~ '[[:cntrl:]]'),
	starts_at      timestamptz NOT NULL,
	ends_at        timestamptz NOT NULL,
	spots          integer NOT NULL CHECK (spots BETWEEN 1 AND 1000),
	skill_ids      uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(skill_ids) <= 20),
	public         boolean NOT NULL DEFAULT false,
	public_key     text NOT NULL UNIQUE CHECK (public_key ~ '^[a-z0-9]{12}$'),
	created_by     uuid REFERENCES users (id),
	deleted_at     timestamptz,
	created_at     timestamptz NOT NULL DEFAULT now(),
	updated_at     timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT shifts_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT shifts_titled CHECK (title_en IS NOT NULL OR title_fr IS NOT NULL),
	CONSTRAINT shifts_times_sensible CHECK (ends_at > starts_at AND ends_at <= starts_at + interval '24 hours')
);

CREATE INDEX shifts_list ON shifts (tenant_id, starts_at, id) WHERE deleted_at IS NULL;
CREATE INDEX shifts_deleted ON shifts (deleted_at) WHERE deleted_at IS NOT NULL;

-- Someone on a shift. The team signs people up (confirmed at once); the
-- public asks on the shift's page, which holds a spot for 24 hours
-- (held, with what they typed and the link's token) until they follow
-- the link in their email: then the person is found or added, and what
-- they typed is cleared. attended and no_show are marked after.
CREATE TABLE shift_signups (
	id                uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id         uuid NOT NULL REFERENCES tenants (id),
	shift_id          uuid NOT NULL,
	person_id         uuid,
	status            text NOT NULL CHECK (status IN ('held', 'confirmed', 'cancelled', 'attended', 'no_show')),
	source            text NOT NULL CHECK (source IN ('team', 'public')),
	language          text CHECK (language IN ('en', 'fr')),
	first_name        text CHECK (length(first_name) BETWEEN 1 AND 100),
	last_name         text CHECK (length(last_name) <= 100),
	email             text CHECK (length(email) BETWEEN 3 AND 254),
	keep_informed     boolean NOT NULL DEFAULT false,
	token_hash        bytea UNIQUE CHECK (length(token_hash) = 32),
	link_sent_at      timestamptz,
	held_until        timestamptz,
	signed_up_by      uuid REFERENCES users (id),
	confirmed_at      timestamptz,
	status_changed_by uuid REFERENCES users (id),
	status_changed_at timestamptz,
	created_at        timestamptz NOT NULL DEFAULT now(),
	updated_at        timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT shift_signups_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT shift_signups_shift_fkey FOREIGN KEY (tenant_id, shift_id) REFERENCES shifts (tenant_id, id),
	CONSTRAINT shift_signups_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT shift_signups_held_has_details CHECK (status <> 'held' OR (
		person_id IS NULL AND source = 'public' AND language IS NOT NULL AND first_name IS NOT NULL
		AND last_name IS NOT NULL AND email IS NOT NULL AND held_until IS NOT NULL)),
	CONSTRAINT shift_signups_others_cleared CHECK (status = 'held' OR (
		person_id IS NOT NULL AND first_name IS NULL AND last_name IS NULL AND email IS NULL))
);

-- One place on a shift per person, however many times they ask.
CREATE UNIQUE INDEX shift_signups_one_per_person ON shift_signups (tenant_id, shift_id, person_id)
	WHERE person_id IS NOT NULL AND status <> 'cancelled';
CREATE INDEX shift_signups_shift ON shift_signups (shift_id, created_at, id);
CREATE INDEX shift_signups_person ON shift_signups (person_id);
CREATE INDEX shift_signups_held ON shift_signups (shift_id, lower(email)) WHERE status = 'held';

-- Hours a person gave: from a shift they attended (signup_id, at most
-- once each), or logged by hand. minutes may be changed by the team.
CREATE TABLE volunteer_hours (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	person_id   uuid NOT NULL,
	shift_id    uuid,
	signup_id   uuid,
	worked_on   date NOT NULL CHECK (worked_on BETWEEN date '2000-01-01' AND date '2999-12-31'),
	minutes     integer NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
	note        text NOT NULL DEFAULT '' CHECK (length(note) <= 500),
	recorded_by uuid REFERENCES users (id),
	deleted_at  timestamptz,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT volunteer_hours_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT volunteer_hours_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT volunteer_hours_shift_fkey FOREIGN KEY (tenant_id, shift_id) REFERENCES shifts (tenant_id, id),
	CONSTRAINT volunteer_hours_signup_fkey FOREIGN KEY (tenant_id, signup_id) REFERENCES shift_signups (tenant_id, id),
	CONSTRAINT volunteer_hours_signup_has_shift CHECK (signup_id IS NULL OR shift_id IS NOT NULL)
);

CREATE UNIQUE INDEX volunteer_hours_once_per_signup ON volunteer_hours (tenant_id, signup_id)
	WHERE signup_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX volunteer_hours_person ON volunteer_hours (person_id, worked_on DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX volunteer_hours_shift ON volunteer_hours (shift_id);
CREATE INDEX volunteer_hours_deleted ON volunteer_hours (deleted_at) WHERE deleted_at IS NOT NULL;

CREATE TRIGGER volunteer_skills_set_updated_at BEFORE UPDATE ON volunteer_skills
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER volunteer_profiles_set_updated_at BEFORE UPDATE ON volunteer_profiles
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER shifts_set_updated_at BEFORE UPDATE ON shifts
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER shift_signups_set_updated_at BEFORE UPDATE ON shift_signups
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER volunteer_hours_set_updated_at BEFORE UPDATE ON volunteer_hours
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE volunteer_skills ENABLE ROW LEVEL SECURITY;
ALTER TABLE volunteer_skills FORCE ROW LEVEL SECURITY;
ALTER TABLE volunteer_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE volunteer_profiles FORCE ROW LEVEL SECURITY;
ALTER TABLE shifts ENABLE ROW LEVEL SECURITY;
ALTER TABLE shifts FORCE ROW LEVEL SECURITY;
ALTER TABLE shift_signups ENABLE ROW LEVEL SECURITY;
ALTER TABLE shift_signups FORCE ROW LEVEL SECURITY;
ALTER TABLE volunteer_hours ENABLE ROW LEVEL SECURITY;
ALTER TABLE volunteer_hours FORCE ROW LEVEL SECURITY;

CREATE POLICY volunteer_skills_tenant_isolation ON volunteer_skills
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY volunteer_profiles_tenant_isolation ON volunteer_profiles
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY shifts_tenant_isolation ON shifts
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY shift_signups_tenant_isolation ON shift_signups
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY volunteer_hours_tenant_isolation ON volunteer_hours
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON volunteer_skills, volunteer_profiles, shifts, shift_signups, volunteer_hours TO writ_app;

-- A shift's page and a confirmation link carry a key or a token and
-- nothing else, so the tenant is not known until it is found. As for
-- signup forms (migration 00025), two narrow functions look up exactly one
-- key or token across tenants, through policies that apply to writ_owner
-- only and only to the value being looked up, and return ids.
CREATE POLICY shifts_public_lookup ON shifts
	FOR SELECT TO writ_owner
	USING (public_key = NULLIF(current_setting('app.shift_key', true), ''));
CREATE POLICY shift_signups_token_lookup ON shift_signups
	FOR SELECT TO writ_owner
	USING (token_hash = decode(NULLIF(current_setting('app.shift_signup_token_hash', true), ''), 'hex'));

-- +goose StatementBegin
CREATE FUNCTION find_volunteer_shift(p_key text)
RETURNS TABLE (tenant_id uuid, shift_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_key IS NULL OR p_key !~ '^[a-z0-9]{12}$' THEN
		RETURN;
	END IF;
	PERFORM set_config('app.shift_key', p_key, true);
	RETURN QUERY
		SELECT s.tenant_id, s.id FROM public.shifts s
		WHERE s.public_key = p_key AND s.public AND s.deleted_at IS NULL;
	PERFORM set_config('app.shift_key', '', true);
END
$$;

CREATE FUNCTION find_shift_signup(p_token_hash bytea)
RETURNS TABLE (tenant_id uuid, signup_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	IF p_token_hash IS NULL OR length(p_token_hash) <> 32 THEN
		RETURN;
	END IF;
	PERFORM set_config('app.shift_signup_token_hash', encode(p_token_hash, 'hex'), true);
	RETURN QUERY
		SELECT s.tenant_id, s.id FROM public.shift_signups s
		WHERE s.token_hash = p_token_hash;
	PERFORM set_config('app.shift_signup_token_hash', '', true);
END
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION find_volunteer_shift(text) FROM PUBLIC;
REVOKE ALL ON FUNCTION find_shift_signup(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION find_volunteer_shift(text) TO writ_app;
GRANT EXECUTE ON FUNCTION find_shift_signup(bytea) TO writ_app;

-- Consent given by ticking "keep me informed" on a shift's page is
-- recorded as its own source. consent_events is the contacts module's;
-- only its list of sources changes.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'volunteer_shift', 'other'
));

-- +goose Down
-- Fails once consent has been recorded from a shift's page.
ALTER TABLE consent_events DROP CONSTRAINT consent_events_source_check;
ALTER TABLE consent_events ADD CONSTRAINT consent_events_source_check CHECK (source IN (
	'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'spam_complaint', 'other'
));
DROP FUNCTION find_shift_signup(bytea);
DROP FUNCTION find_volunteer_shift(text);
DROP TABLE volunteer_hours;
DROP TABLE shift_signups;
DROP TABLE shifts;
DROP TABLE volunteer_profiles;
DROP TABLE volunteer_skills;
