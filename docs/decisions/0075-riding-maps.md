# 0075: Riding maps, part 1: places and ridings

Date: 2026-12-12

Issue #195. Built from docs/proposals/riding-maps.md. This is the first
of two pull requests: households placed and put in ridings. The map page
itself (tiles and grid cells) is the second, and will add to this note.

## Who gets it

Every kind of workspace; there is no pack. An office serves a riding, a
campaign runs in one, and a charity or business can still see where its
people are.

| | Owner | Admin | Staff | Volunteer |
|---|---|---|---|---|
| See a household's riding and how it was placed, the sets of boundaries (`person.read`) | yes | yes | yes | |
| See the workspace's riding (`tenant.read`) | yes | yes | yes | yes |
| Choose or clear the workspace's riding (`tenant.update`) | yes | yes | | |

No new permission: places are part of a person's details. The map page
will decide whether it needs its own.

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
- No `map.read` permission yet; see above.
- Address files are loaded with batched inserts through
  `geo_add_addresses`, because PostgreSQL refuses `COPY` into a table
  under row-level security.

## Not done here

- The map page, its tiles from S3 and grid cells instead of points:
  part 2.
- Loading real data in staging, and checking each provincial
  boundary licence: docs/before-launch.md.
