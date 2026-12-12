-- +goose Up

-- Places: households placed on a map by Writ's own geocoder, and the
-- ridings (electoral districts) they fall in (decision 0075, issue #195).
--
-- PostGIS is created by the role bootstrap (db/initdb/01-roles.sh), which
-- runs as a superuser or the RDS admin, in its own schema. This migration
-- only checks it is there, with a message saying what to do if not.
-- +goose StatementBegin
DO $$
BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'postgis') THEN
		RAISE EXCEPTION 'PostGIS is not installed: run db/initdb/01-roles.sh again as the database admin (decision 0075)';
	END IF;
END
$$;
-- +goose StatementEnd

-- ---- Reference data: open data loaded by cmd/geodata ----
--
-- These tables belong to no tenant and hold no personal data: published
-- addresses, postal areas and electoral boundaries. writ_owner loads
-- them (the operator's tool); writ_app only reads them. Like every table
-- they are under forced row-level security, with policies that say so.

-- One loaded file of addresses or postal areas, with where it came from
-- and under which licence, so a point can say what placed it.
CREATE TABLE geo_data_sets (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	kind         text NOT NULL CHECK (kind IN ('addresses', 'postal_areas')),
	name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
	source       text NOT NULL CHECK (length(source) BETWEEN 1 AND 500),
	licence      text NOT NULL CHECK (length(licence) BETWEEN 1 AND 200),
	published_on date,
	rows_loaded  integer NOT NULL DEFAULT 0 CHECK (rows_loaded >= 0),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now()
);

-- An address point. The parts are normalised by package geo (the same
-- code normalises a household's address before matching): number is the
-- civic number in upper case without spaces ("12A"), number_int its
-- leading digits, street and municipality are keys ("main st", "saint
-- johns").
CREATE TABLE geo_addresses (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	data_set_id  uuid NOT NULL REFERENCES geo_data_sets (id) ON DELETE CASCADE,
	province     text NOT NULL CHECK (province IN ('AB', 'BC', 'MB', 'NB', 'NL', 'NS', 'NT', 'NU', 'ON', 'PE', 'QC', 'SK', 'YT')),
	municipality text NOT NULL CHECK (length(municipality) BETWEEN 1 AND 200),
	street       text NOT NULL CHECK (length(street) BETWEEN 1 AND 300),
	number       text NOT NULL CHECK (length(number) BETWEEN 1 AND 20),
	number_int   integer NOT NULL CHECK (number_int >= 0),
	postal_code  text CHECK (postal_code ~ '^[A-Z][0-9][A-Z] [0-9][A-Z][0-9]$'),
	point        postgis.geometry(Point, 4326) NOT NULL,
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX geo_addresses_in_municipality ON geo_addresses (province, municipality, street, number_int);
CREATE INDEX geo_addresses_on_street ON geo_addresses (province, street, number);
CREATE INDEX geo_addresses_data_set ON geo_addresses (data_set_id);

-- A forward sortation area: the first three characters of a postal code
-- and the area they cover (Statistics Canada's boundary file).
CREATE TABLE geo_postal_areas (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	data_set_id uuid NOT NULL REFERENCES geo_data_sets (id) ON DELETE CASCADE,
	fsa         text NOT NULL CHECK (fsa ~ '^[A-Z][0-9][A-Z]$'),
	area        postgis.geometry(MultiPolygon, 4326) NOT NULL,
	-- A point inside the area (ST_PointOnSurface), for households placed
	-- by their postal code alone.
	centre      postgis.geometry(Point, 4326) NOT NULL,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT geo_postal_areas_one_per_set UNIQUE (data_set_id, fsa)
);
CREATE INDEX geo_postal_areas_fsa ON geo_postal_areas (fsa);

-- A set of electoral boundaries: one level (federal, or one province's)
-- as drawn at one redistribution. Old sets are kept.
CREATE TABLE district_sets (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	level        text NOT NULL CHECK (level IN ('federal', 'provincial')),
	province     text CHECK (province IN ('AB', 'BC', 'MB', 'NB', 'NL', 'NS', 'NT', 'NU', 'ON', 'PE', 'QC', 'SK', 'YT')),
	name_en      text NOT NULL CHECK (length(name_en) BETWEEN 1 AND 200),
	name_fr      text NOT NULL CHECK (length(name_fr) BETWEEN 1 AND 200),
	-- The first election the boundaries apply to, or when they took effect.
	effective_on date NOT NULL,
	source       text NOT NULL CHECK (length(source) BETWEEN 1 AND 500),
	licence      text NOT NULL CHECK (length(licence) BETWEEN 1 AND 200),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT district_sets_province CHECK ((level = 'federal') = (province IS NULL))
);

CREATE TABLE electoral_districts (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	set_id     uuid NOT NULL REFERENCES district_sets (id) ON DELETE CASCADE,
	code       text NOT NULL CHECK (length(code) BETWEEN 1 AND 20),
	name_en    text NOT NULL CHECK (length(name_en) BETWEEN 1 AND 200),
	name_fr    text NOT NULL CHECK (length(name_fr) BETWEEN 1 AND 200),
	area       postgis.geometry(MultiPolygon, 4326) NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT electoral_districts_one_code UNIQUE (set_id, code),
	-- The target of household_districts' foreign key, which carries the set.
	CONSTRAINT electoral_districts_set_id_id_key UNIQUE (set_id, id)
);

-- Spatial indexes, created after the tables so their operator class
-- comes from the postgis schema.
CREATE INDEX geo_addresses_point ON geo_addresses USING gist (point postgis.gist_geometry_ops_2d);
CREATE INDEX geo_postal_areas_area ON geo_postal_areas USING gist (area postgis.gist_geometry_ops_2d);
CREATE INDEX electoral_districts_area ON electoral_districts USING gist (area postgis.gist_geometry_ops_2d);

-- ---- Tenant data ----

-- The job that places households reads those changed since it last
-- looked (contacts.HouseholdsChangedSince).
CREATE INDEX households_changed ON households (tenant_id, updated_at, id);

-- Where a household is, as placed by the geocoder. One row per household
-- once it has been tried: point is null when nothing placed it, so it is
-- not tried again until its address or the reference data change.
CREATE TABLE household_points (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	household_id uuid NOT NULL,
	point        postgis.geometry(Point, 4326),
	-- The point's coordinates as plain numbers, for queries that do not
	-- need PostGIS.
	lon          double precision GENERATED ALWAYS AS (postgis.ST_X(point)) STORED,
	lat          double precision GENERATED ALWAYS AS (postgis.ST_Y(point)) STORED,
	accuracy     text NOT NULL CHECK (accuracy IN ('address', 'street', 'postal_area', 'none')),
	-- SHA-256 of the address it was placed from, so a changed address is
	-- noticed and placed again.
	address_hash bytea NOT NULL CHECK (length(address_hash) = 32),
	-- The file of addresses or postal areas that placed it, if any.
	data_set_id  uuid REFERENCES geo_data_sets (id) ON DELETE SET NULL,
	placed_at    timestamptz NOT NULL DEFAULT now(),
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT household_points_point CHECK ((point IS NULL) = (accuracy = 'none')),
	CONSTRAINT household_points_one UNIQUE (tenant_id, household_id),
	-- The household is deleted for good only by the purge tool; its point
	-- goes with it.
	CONSTRAINT household_points_household FOREIGN KEY (tenant_id, household_id)
		REFERENCES households (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX household_points_point ON household_points USING gist (point postgis.gist_geometry_ops_2d);

-- The district of each set that contains a household's point.
CREATE TABLE household_districts (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	household_id uuid NOT NULL,
	set_id       uuid NOT NULL,
	district_id  uuid NOT NULL,
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT household_districts_one_per_set UNIQUE (tenant_id, household_id, set_id),
	CONSTRAINT household_districts_household FOREIGN KEY (tenant_id, household_id)
		REFERENCES households (tenant_id, id) ON DELETE CASCADE,
	CONSTRAINT household_districts_district FOREIGN KEY (set_id, district_id)
		REFERENCES electoral_districts (set_id, id) ON DELETE CASCADE
);
CREATE INDEX household_districts_district ON household_districts (tenant_id, district_id);

-- How far the job that places households has got in a tenant: it looks
-- only at households changed since households_seen_until (less a margin),
-- and at all of them when reference data arrived after data_seen_at.
CREATE TABLE place_scans (
	tenant_id             uuid PRIMARY KEY REFERENCES tenants (id),
	households_seen_until timestamptz NOT NULL,
	data_seen_at          timestamptz NOT NULL,
	created_at            timestamptz NOT NULL DEFAULT now(),
	updated_at            timestamptz NOT NULL DEFAULT now()
);

-- The workspace's own riding, chosen by an owner or admin.
CREATE TABLE tenant_ridings (
	tenant_id   uuid PRIMARY KEY REFERENCES tenants (id),
	district_id uuid NOT NULL REFERENCES electoral_districts (id) ON DELETE CASCADE,
	chosen_by   uuid REFERENCES users (id),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER geo_data_sets_set_updated_at BEFORE UPDATE ON geo_data_sets FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER geo_addresses_set_updated_at BEFORE UPDATE ON geo_addresses FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER geo_postal_areas_set_updated_at BEFORE UPDATE ON geo_postal_areas FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER district_sets_set_updated_at BEFORE UPDATE ON district_sets FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER electoral_districts_set_updated_at BEFORE UPDATE ON electoral_districts FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER household_points_set_updated_at BEFORE UPDATE ON household_points FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER household_districts_set_updated_at BEFORE UPDATE ON household_districts FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER place_scans_set_updated_at BEFORE UPDATE ON place_scans FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER tenant_ridings_set_updated_at BEFORE UPDATE ON tenant_ridings FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE geo_data_sets ENABLE ROW LEVEL SECURITY;
ALTER TABLE geo_data_sets FORCE ROW LEVEL SECURITY;
ALTER TABLE geo_addresses ENABLE ROW LEVEL SECURITY;
ALTER TABLE geo_addresses FORCE ROW LEVEL SECURITY;
ALTER TABLE geo_postal_areas ENABLE ROW LEVEL SECURITY;
ALTER TABLE geo_postal_areas FORCE ROW LEVEL SECURITY;
ALTER TABLE district_sets ENABLE ROW LEVEL SECURITY;
ALTER TABLE district_sets FORCE ROW LEVEL SECURITY;
ALTER TABLE electoral_districts ENABLE ROW LEVEL SECURITY;
ALTER TABLE electoral_districts FORCE ROW LEVEL SECURITY;
ALTER TABLE household_points ENABLE ROW LEVEL SECURITY;
ALTER TABLE household_points FORCE ROW LEVEL SECURITY;
ALTER TABLE household_districts ENABLE ROW LEVEL SECURITY;
ALTER TABLE household_districts FORCE ROW LEVEL SECURITY;
ALTER TABLE place_scans ENABLE ROW LEVEL SECURITY;
ALTER TABLE place_scans FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_ridings ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_ridings FORCE ROW LEVEL SECURITY;

-- Reference data: everyone reads it, only writ_owner (the loader)
-- writes it. writ_app is granted SELECT and nothing else, so its policy
-- is for reading only.
CREATE POLICY geo_data_sets_read ON geo_data_sets FOR SELECT TO writ_app USING (true);
CREATE POLICY geo_addresses_read ON geo_addresses FOR SELECT TO writ_app USING (true);
CREATE POLICY geo_postal_areas_read ON geo_postal_areas FOR SELECT TO writ_app USING (true);
CREATE POLICY district_sets_read ON district_sets FOR SELECT TO writ_app USING (true);
CREATE POLICY electoral_districts_read ON electoral_districts FOR SELECT TO writ_app USING (true);
CREATE POLICY geo_data_sets_load ON geo_data_sets TO writ_owner USING (true) WITH CHECK (true);
CREATE POLICY geo_addresses_load ON geo_addresses TO writ_owner USING (true) WITH CHECK (true);
CREATE POLICY geo_postal_areas_load ON geo_postal_areas TO writ_owner USING (true) WITH CHECK (true);
CREATE POLICY district_sets_load ON district_sets TO writ_owner USING (true) WITH CHECK (true);
CREATE POLICY electoral_districts_load ON electoral_districts TO writ_owner USING (true) WITH CHECK (true);

CREATE POLICY household_points_tenant_isolation ON household_points
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY household_districts_tenant_isolation ON household_districts
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY place_scans_tenant_isolation ON place_scans
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY tenant_ridings_tenant_isolation ON tenant_ridings
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT ON geo_data_sets, geo_addresses, geo_postal_areas, district_sets, electoral_districts TO writ_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON household_points, household_districts TO writ_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON tenant_ridings TO writ_app;
GRANT SELECT, INSERT, UPDATE ON place_scans TO writ_app;

-- ---- Functions: the PostGIS work, kept out of the Go queries ----
--
-- Each runs as its caller (not SECURITY DEFINER), so row-level security
-- applies as usual.

-- +goose StatementBegin

-- geo_place finds a point for a normalised address, best first:
--   1. the same number on the same street in the same municipality;
--   2. the same number on the same street inside the postal area (towns
--      that merged into a city are written either way);
--   3. the nearest number on the same street, in the municipality or the
--      postal area ('street');
--   4. a point inside the postal area ('postal_area').
-- No row when nothing matches.
CREATE FUNCTION geo_place(p_province text, p_municipality text, p_street text, p_number text, p_number_int integer, p_fsa text)
RETURNS TABLE (lon double precision, lat double precision, accuracy text, data_set_id uuid)
LANGUAGE plpgsql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_area postgis.geometry;
BEGIN
	IF p_fsa IS NOT NULL THEN
		SELECT pa.area INTO v_area FROM public.geo_postal_areas pa
		WHERE pa.fsa = p_fsa ORDER BY pa.created_at DESC, pa.id DESC LIMIT 1;
	END IF;

	IF p_street IS NOT NULL AND p_number IS NOT NULL THEN
		RETURN QUERY
			SELECT postgis.ST_X(a.point), postgis.ST_Y(a.point), 'address'::text, a.data_set_id
			FROM public.geo_addresses a
			WHERE a.province = p_province AND a.municipality = p_municipality AND a.street = p_street AND a.number = p_number
			ORDER BY a.created_at DESC, a.id DESC LIMIT 1;
		IF FOUND THEN RETURN; END IF;

		IF v_area IS NOT NULL THEN
			RETURN QUERY
				SELECT postgis.ST_X(a.point), postgis.ST_Y(a.point), 'address'::text, a.data_set_id
				FROM public.geo_addresses a
				WHERE a.province = p_province AND a.street = p_street AND a.number = p_number
				  AND postgis.ST_Contains(v_area, a.point)
				ORDER BY a.created_at DESC, a.id DESC LIMIT 1;
			IF FOUND THEN RETURN; END IF;
		END IF;

		RETURN QUERY
			SELECT postgis.ST_X(a.point), postgis.ST_Y(a.point), 'street'::text, a.data_set_id
			FROM public.geo_addresses a
			WHERE a.province = p_province AND a.street = p_street
			  AND (a.municipality = p_municipality OR (v_area IS NOT NULL AND postgis.ST_Contains(v_area, a.point)))
			ORDER BY abs(a.number_int - p_number_int), a.id LIMIT 1;
		IF FOUND THEN RETURN; END IF;
	END IF;

	IF p_fsa IS NOT NULL THEN
		RETURN QUERY
			SELECT postgis.ST_X(pa.centre), postgis.ST_Y(pa.centre), 'postal_area'::text, pa.data_set_id
			FROM public.geo_postal_areas pa
			WHERE pa.fsa = p_fsa ORDER BY pa.created_at DESC, pa.id DESC LIMIT 1;
	END IF;
END
$$;

-- geo_set_household_point records where a household is (or that nothing
-- placed it, with null lon and lat) and the district of each set that
-- contains it. In the caller's tenant.
CREATE FUNCTION geo_set_household_point(p_household uuid, p_lon double precision, p_lat double precision, p_accuracy text, p_address_hash bytea, p_data_set uuid)
RETURNS void
LANGUAGE plpgsql VOLATILE
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_point postgis.geometry;
BEGIN
	IF p_lon IS NOT NULL AND p_lat IS NOT NULL THEN
		v_point := postgis.ST_SetSRID(postgis.ST_MakePoint(p_lon, p_lat), 4326);
	END IF;
	INSERT INTO public.household_points (tenant_id, household_id, point, accuracy, address_hash, data_set_id, placed_at)
	VALUES (public.current_tenant_id(), p_household, v_point, p_accuracy, p_address_hash, p_data_set, now())
	ON CONFLICT ON CONSTRAINT household_points_one DO UPDATE
	SET point = EXCLUDED.point, accuracy = EXCLUDED.accuracy, address_hash = EXCLUDED.address_hash,
		data_set_id = EXCLUDED.data_set_id, placed_at = EXCLUDED.placed_at;

	DELETE FROM public.household_districts WHERE household_id = p_household;
	IF v_point IS NOT NULL THEN
		INSERT INTO public.household_districts (tenant_id, household_id, set_id, district_id)
		SELECT public.current_tenant_id(), p_household, d.set_id, d.id
		FROM public.electoral_districts d
		WHERE postgis.ST_Contains(d.area, v_point)
		ON CONFLICT ON CONSTRAINT household_districts_one_per_set DO NOTHING;
	END IF;
END
$$;

-- geo_data_changed_at is when reference data last arrived: households
-- placed before it are placed again.
CREATE FUNCTION geo_data_changed_at()
RETURNS timestamptz
LANGUAGE sql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT greatest(
		(SELECT max(updated_at) FROM public.geo_data_sets),
		(SELECT max(updated_at) FROM public.district_sets),
		'-infinity'::timestamptz
	)
$$;

-- households_in_district and district_known are how other modules use
-- places in their own queries (contacts' list filter): they publish what
-- the geo module knows without those modules reading its tables, as the
-- find_* functions do for public links.
CREATE FUNCTION households_in_district(p_district uuid)
RETURNS SETOF uuid
LANGUAGE sql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT hd.household_id FROM public.household_districts hd WHERE hd.district_id = p_district
$$;

CREATE FUNCTION district_known(p_district uuid)
RETURNS boolean
LANGUAGE sql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT EXISTS (SELECT 1 FROM public.electoral_districts d WHERE d.id = p_district)
$$;

-- The loader's functions (writ_owner).

-- geo_add_addresses adds one batch of address points from the loader,
-- given as arrays of equal length (COPY is not allowed into a table under
-- row-level security). An empty postal code is none.
CREATE FUNCTION geo_add_addresses(p_data_set uuid, p_province text[], p_municipality text[], p_street text[],
	p_number text[], p_number_int integer[], p_postal_code text[], p_lon double precision[], p_lat double precision[])
RETURNS integer
LANGUAGE plpgsql VOLATILE
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_rows integer;
BEGIN
	INSERT INTO public.geo_addresses (data_set_id, province, municipality, street, number, number_int, postal_code, point)
	SELECT p_data_set, a.province, a.municipality, a.street, a.number, a.number_int, NULLIF(a.postal_code, ''),
		postgis.ST_SetSRID(postgis.ST_MakePoint(a.lon, a.lat), 4326)
	FROM unnest(p_province, p_municipality, p_street, p_number, p_number_int, p_postal_code, p_lon, p_lat)
		AS a(province, municipality, street, number, number_int, postal_code, lon, lat);
	GET DIAGNOSTICS v_rows = ROW_COUNT;
	UPDATE public.geo_data_sets SET rows_loaded = rows_loaded + v_rows WHERE id = p_data_set;
	RETURN v_rows;
END
$$;

CREATE FUNCTION geo_add_postal_area(p_data_set uuid, p_fsa text, p_geojson text)
RETURNS void
LANGUAGE plpgsql VOLATILE
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_area postgis.geometry;
BEGIN
	v_area := postgis.ST_Multi(postgis.ST_MakeValid(postgis.ST_SetSRID(postgis.ST_GeomFromGeoJSON(p_geojson), 4326)));
	v_area := postgis.ST_Multi(postgis.ST_CollectionExtract(v_area, 3));
	INSERT INTO public.geo_postal_areas (data_set_id, fsa, area, centre)
	VALUES (p_data_set, p_fsa, v_area, postgis.ST_PointOnSurface(v_area))
	ON CONFLICT ON CONSTRAINT geo_postal_areas_one_per_set DO UPDATE
	SET area = EXCLUDED.area, centre = EXCLUDED.centre;
	UPDATE public.geo_data_sets SET rows_loaded = rows_loaded + 1 WHERE id = p_data_set;
END
$$;

CREATE FUNCTION geo_add_district(p_set uuid, p_code text, p_name_en text, p_name_fr text, p_geojson text)
RETURNS uuid
LANGUAGE plpgsql VOLATILE
SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
	v_area postgis.geometry;
	v_id uuid;
BEGIN
	v_area := postgis.ST_Multi(postgis.ST_MakeValid(postgis.ST_SetSRID(postgis.ST_GeomFromGeoJSON(p_geojson), 4326)));
	v_area := postgis.ST_Multi(postgis.ST_CollectionExtract(v_area, 3));
	INSERT INTO public.electoral_districts (set_id, code, name_en, name_fr, area)
	VALUES (p_set, p_code, p_name_en, p_name_fr, v_area)
	ON CONFLICT ON CONSTRAINT electoral_districts_one_code DO UPDATE
	SET name_en = EXCLUDED.name_en, name_fr = EXCLUDED.name_fr, area = EXCLUDED.area
	RETURNING id INTO v_id;
	UPDATE public.district_sets SET updated_at = now() WHERE id = p_set;
	RETURN v_id;
END
$$;

-- live_tenants lists every live tenant, for the daily job that places
-- households (and, later, any job that visits each tenant). It says only
-- which tenants exist. The tenants table is the tenants module's: this
-- function is its, and tenants.LiveTenants calls it.
CREATE FUNCTION live_tenants()
RETURNS TABLE (tenant_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
	PERFORM set_config('app.live_tenant_scan', 'on', true);
	RETURN QUERY SELECT t.id FROM public.tenants t WHERE t.deleted_at IS NULL ORDER BY t.id;
	PERFORM set_config('app.live_tenant_scan', '', true);
END
$$;
-- +goose StatementEnd

CREATE POLICY tenants_live_scan ON tenants
	FOR SELECT TO writ_owner
	USING (current_setting('app.live_tenant_scan', true) = 'on');

REVOKE ALL ON FUNCTION geo_place(text, text, text, text, integer, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION geo_set_household_point(uuid, double precision, double precision, text, bytea, uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION geo_data_changed_at() FROM PUBLIC;
REVOKE ALL ON FUNCTION households_in_district(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION district_known(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION geo_add_addresses(uuid, text[], text[], text[], text[], integer[], text[], double precision[], double precision[]) FROM PUBLIC;
REVOKE ALL ON FUNCTION geo_add_postal_area(uuid, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION geo_add_district(uuid, text, text, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION live_tenants() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION geo_place(text, text, text, text, integer, text) TO writ_app;
GRANT EXECUTE ON FUNCTION geo_set_household_point(uuid, double precision, double precision, text, bytea, uuid) TO writ_app;
GRANT EXECUTE ON FUNCTION geo_data_changed_at() TO writ_app;
GRANT EXECUTE ON FUNCTION households_in_district(uuid) TO writ_app;
GRANT EXECUTE ON FUNCTION district_known(uuid) TO writ_app;
GRANT EXECUTE ON FUNCTION live_tenants() TO writ_app;

-- Places get a sidebar section a workspace may show or hide (the map,
-- in the second part of decision 0075), after Contacts.
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'events', 'petitions', 'payments', 'memberships', 'shifts', 'volunteers', 'map'
	]::text[]);

-- +goose Down
UPDATE tenants SET sections = array_remove(sections, 'map') WHERE 'map' = ANY (sections);
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'events', 'petitions', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]);
DROP POLICY tenants_live_scan ON tenants;
DROP FUNCTION live_tenants();
DROP FUNCTION geo_add_district(uuid, text, text, text, text);
DROP FUNCTION geo_add_postal_area(uuid, text, text);
DROP FUNCTION geo_add_addresses(uuid, text[], text[], text[], text[], integer[], text[], double precision[], double precision[]);
DROP FUNCTION district_known(uuid);
DROP FUNCTION households_in_district(uuid);
DROP FUNCTION geo_data_changed_at();
DROP FUNCTION geo_set_household_point(uuid, double precision, double precision, text, bytea, uuid);
DROP FUNCTION geo_place(text, text, text, text, integer, text);
DROP TABLE tenant_ridings;
DROP TABLE place_scans;
DROP TABLE household_districts;
DROP TABLE household_points;
DROP INDEX households_changed;
DROP TABLE electoral_districts;
DROP TABLE district_sets;
DROP TABLE geo_postal_areas;
DROP TABLE geo_addresses;
DROP TABLE geo_data_sets;

