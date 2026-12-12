# 0075: Riding maps

Date: 2026-12-12

Issue #195. Built from docs/proposals/riding-maps.md, in two pull
requests: part 1 placed households and put them in ridings; part 2 (the
end of this note) is the map page, its basemap and its counts.

## Who gets it

Every kind of workspace; there is no pack. An office serves a riding, a
campaign runs in one, and a charity or business can still see where its
people are.

| | Owner | Admin | Staff | Volunteer |
|---|---|---|---|---|
| See a household's riding and how it was placed, the sets of boundaries (`person.read`) | yes | yes | yes | |
| See the workspace's riding (`tenant.read`) | yes | yes | yes | yes |
| Choose or clear the workspace's riding (`tenant.update`) | yes | yes | | |
| Open the map, see a riding's outline and the riding at a point (`map.read`) | yes | yes | yes | |
| The map's cases layer (`map.read` and `case.read`) | yes | yes | yes | |

Places need no permission of their own: they are part of a person's
details. The map has one, `map.read`, so that a workspace's role table
says plainly who sees where everyone lives at a glance; it is given to
the same roles as `person.read`.

## Writ geocodes addresses itself

No outside map or geocoding service is called, so no address leaves
Writ. Addresses are matched in PostgreSQL with PostGIS against open
data that an operator loads with `cmd/geodata`
(docs/runbooks/geodata.md):

- Statistics Canada's Open Database of Addresses, and OpenStreetMap
  address points to fill gaps;
- Statistics Canada's forward sortation area boundaries (postal codes'
  first three characters);
- electoral boundaries: first the federal 2023 Representation Order.

An address is placed by the first of these that matches (function
`geo_place`):

1. **address**: the same civic number on the same street in the same
   municipality, or inside the postal area (towns that merged into a city
   are written either way);
2. **street**: the nearest civic number on that street;
3. **postal_area**: a point inside the postal area;
4. otherwise **none**: not placed (outside Canada, no province, or not in
   the data).

Package `geo` normalises both sides the same way (`normalise.go`): case,
accents, units ("Apt 4", "12-345"), street types and directions in
English and French ("boul." and "Blvd" meet; a leading French type
moves to the end), "St" before a name read as Saint.

`geo.Geocoder` is the seam. If many households stay `postal_area` or
`none`, Pelias (self-hosted, same AWS region) can replace `geo.PostGIS`
behind it without changing anything else.

## What changed

- **PostgreSQL with PostGIS.** Local development and tests use our own
  image (`api/db/postgres/Dockerfile`: `postgres:18-trixie` and the
  PostgreSQL project's PostGIS package), because the official PostGIS
  images are amd64 only and this team uses Apple silicon and Graviton.
  RDS has PostGIS built in. The extension lives in schema `postgis`, so
  `public` holds only Writ's objects, and is created by the role script
  (it needs a superuser or the RDS admin), not a migration; migration
  00086 only checks it is there. SQL names PostGIS functions
  `postgis.ST_...`.
- **Reference tables** (`geo_data_sets`, `geo_addresses`,
  `geo_postal_areas`, `district_sets`, `electoral_districts`): no tenant,
  no personal data. Forced row-level security like every table, with
  policies: writ_app may read, writ_owner (the loader) may write. Old
  sets of boundaries are kept.
- **Tenant tables** (`household_points`, `household_districts`,
  `place_scans`, `tenant_ridings`), under forced row-level security on
  the tenant, with cross-tenant tests. A point is removed with its
  household (foreign key), so the purge needs nothing new. As
  everywhere, the API role deletes nothing: a household outside every
  riding of a set keeps a row with no district, and clearing the riding
  empties it. The point's
  coordinates are never returned by the API.
- **The job.** `geo.scan` runs every ten minutes and queues `geo.place`
  for each live tenant (through `live_tenants()`, a tenants function).
  `geo.place` looks at households changed since its last scan
  (contacts.HouseholdsChangedSince), or at all of them when reference
  data arrived since, and places each whose address hash changed. A new
  or moved household is placed within ten minutes. There is no hook in
  contacts: the scan finds changes by `updated_at`.
- **Other modules' use.** contacts' list filter calls
  `households_in_district(id)` and `district_known(id)`, SQL functions
  the geo module publishes, rather than reading its tables; geo reads
  addresses through contacts' Go functions.
- **API**: `GET .../households/{id}/place` (accuracy, when, ridings),
  `GET .../district-sets`, `GET .../district-sets/{id}/districts?q=`,
  `GET`, `PUT` and `DELETE .../riding` (audited as `riding.chosen` and
  `riding.cleared`). List filters take `district_id`. Exports have a
  Riding column (Circonscription in French) once Writ has boundaries:
  the riding of the workspace's own set, or of the newest federal set.
- **Web**: a Riding section in Settings (choose from a set by searching
  its names), the riding and how the address was placed on the person
  page's household card, and a riding choice in the list form.

## Simpler than the proposal

- No contacts hook queueing a job on every household change: the
  ten-minute scan is enough and keeps contacts unaware of geo.
- Address files are loaded with batched inserts through
  `geo_add_addresses`, because PostgreSQL refuses `COPY` into a table
  under row-level security.

## Part 2: the map

- **Counts, not points.** `POST .../map/cells` takes a box, a zoom
  (0-22) and either the list filter (`people`, the same block as
  ListPeople's, which a test keeps equal) or the cases filter (status
  open or waiting, topic, assignee). It counts households and people in
  squares of `360*64/(512*2^zoom)` degrees, about 64 pixels. A square
  of five households or more is shown at its people's average point, so
  the count sits where they are and stays put as the map zooms; a square
  of fewer is shown at its centre, since an average of one or two could
  give a household's point away. Never a household's point. At most 4,000
  squares; `truncated` says there were more. From zoom 16 it returns
  households instead, at most 500, with their people's ids and names
  (the page shows names only for the one selected). Households placed
  only by postal area are left out: their point is the area's middle,
  not theirs. The cases layer counts people with a case not closed.
  The geo module reads points through `household_points_in(box)`, an
  SQL function under the caller's row-level security; contacts and
  cases answer with their own Go functions.
- **Outlines and clicks.** `GET .../districts/{id}/shape?zoom=` returns
  a riding as GeoJSON, simplified for the zoom (0-14);
  `GET .../district-sets/{id}/district-at?lon=&lat=` names the riding at
  a point.
- **The basemap.** One PMTiles file (Protomaps' schema, OpenStreetMap
  data, cut to Canada) in a private S3 bucket (`map_tiles_enabled`), or
  a file locally (`MAP_TILES_FILE`). Package maptiles reads it with its
  own PMTiles v3 reader through ranged reads, and
  `GET /v1/map-tiles/{z}/{x}/{y}` (z 0-15) serves a tile with no token:
  tiles hold OpenStreetMap data only, and their address says only which
  square. 204 for no tile, 503 `provider_not_configured` without a
  file. Tiles have their own rate limit (3,000 a minute per address,
  bursts of 600), apart from other public requests, and CORS allows
  WEB_URL for them.
- **Nothing leaves for a third party.** The web app builds the style
  from @protomaps/basemaps with every label in one font whose glyphs it
  serves itself (public/map/fonts, Noto Sans under the OFL) and no
  icons, so the browser asks only Writ's API and web app. The map
  credits OpenStreetMap. MapLibre's worker is copied from the installed
  package into public/map before `dev` and `build`
  (web/scripts/maplibre-worker.mjs; git ignores the copy) and named with
  setWorkerUrl, because bundling moves MapLibre away from the worker file
  it would otherwise look for beside itself.
- **Web**: Map in the sidebar (section `map`, first among the
  choosable ones; set-up's "requests" goal shows it). Show everyone, a
  saved list, a tag, or people with open cases (status, topic, assigned
  to me); counts or a heat map; select a square to go closer, a
  household to see its people's names as links; select anywhere to name
  the riding there. The workspace's riding is outlined, and the map
  starts on it. A line of text under the map says what is in view.

## Not done here

- Loading real data and the basemap in staging, checking each
  provincial boundary licence, and the OpenStreetMap credit:
  docs/before-launch.md.
- Drawing a riding of another set than the workspace's own, and
  printing a map.
