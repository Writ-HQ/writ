-- The map page (decision 0075, part 2): a sidebar section, and functions
-- through which other modules' queries and the map read what the geo
-- module knows, without reading its tables.

-- +goose Up

-- The map is a sidebar section a workspace may show or hide, first after
-- Contacts.
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'map', 'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'events', 'petitions', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]);

-- The tenant's households placed by address or street whose point is in
-- the box. Households placed only by their postal area are left out:
-- their point is the area's, not theirs. Row-level security keeps it to
-- the tenant.
-- +goose StatementBegin
CREATE FUNCTION household_points_in(p_west double precision, p_south double precision, p_east double precision, p_north double precision)
RETURNS TABLE (household_id uuid, lon double precision, lat double precision)
LANGUAGE sql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT hp.household_id, hp.lon, hp.lat
	FROM public.household_points hp
	WHERE hp.accuracy IN ('address', 'street')
	  AND postgis.ST_Intersects(hp.point, postgis.ST_MakeEnvelope(p_west, p_south, p_east, p_north, 4326))
$$;
-- +goose StatementEnd

-- A riding's outline as GeoJSON, simplified to p_tolerance degrees, with
-- five decimals (about a metre). NULL for an unknown riding.
-- +goose StatementBegin
CREATE FUNCTION geo_district_shape(p_district uuid, p_tolerance double precision)
RETURNS text
LANGUAGE sql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT postgis.ST_AsGeoJSON(postgis.ST_Multi(postgis.ST_SimplifyPreserveTopology(d.area, p_tolerance)), 5)
	FROM public.electoral_districts d
	WHERE d.id = p_district
$$;
-- +goose StatementEnd

-- The riding of a set that contains the point, if any.
-- +goose StatementBegin
CREATE FUNCTION geo_district_at(p_set uuid, p_lon double precision, p_lat double precision)
RETURNS uuid
LANGUAGE sql STABLE
SET search_path = pg_catalog, pg_temp
AS $$
	SELECT d.id
	FROM public.electoral_districts d
	WHERE d.set_id = p_set
	  AND postgis.ST_Contains(d.area, postgis.ST_SetSRID(postgis.ST_MakePoint(p_lon, p_lat), 4326))
	ORDER BY d.id
	LIMIT 1
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION household_points_in(double precision, double precision, double precision, double precision) FROM PUBLIC;
REVOKE ALL ON FUNCTION geo_district_shape(uuid, double precision) FROM PUBLIC;
REVOKE ALL ON FUNCTION geo_district_at(uuid, double precision, double precision) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION household_points_in(double precision, double precision, double precision, double precision) TO writ_app;
GRANT EXECUTE ON FUNCTION geo_district_shape(uuid, double precision) TO writ_app;
GRANT EXECUTE ON FUNCTION geo_district_at(uuid, double precision, double precision) TO writ_app;

-- +goose Down
DROP FUNCTION geo_district_at(uuid, double precision, double precision);
DROP FUNCTION geo_district_shape(uuid, double precision);
DROP FUNCTION household_points_in(double precision, double precision, double precision, double precision);
UPDATE tenants SET sections = array_remove(sections, 'map') WHERE 'map' = ANY (sections);
ALTER TABLE tenants
	DROP CONSTRAINT tenants_sections_known,
	ADD CONSTRAINT tenants_sections_known CHECK (sections <@ ARRAY[
		'casework', 'tasks', 'inbox', 'replies', 'posts', 'email', 'forms', 'events', 'petitions', 'payments', 'memberships', 'shifts', 'volunteers'
	]::text[]);
