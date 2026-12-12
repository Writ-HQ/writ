# Riding maps

Status: approved, 2026-12-12 (issue #195), with Writ's own geocoder.
Part 1 (places and ridings) is built: decision 0075. Part 2 (the map) is
next. Pelias can replace the geocoder later
behind the same Go interface: worth doing if, during the pilot, many
people stay "not placed" or are placed only by postal area.

Show a workspace's people and open cases on a map, with the riding
(electoral district) drawn on top. Lists can filter by riding, and
exports gain a riding column. Every address is turned into a point on
Writ's own servers in Canada. No address, name or point is ever sent to
another company.

## Who gets it

- **Every kind of workspace.** A charity planning a canvass or a business
  looking at where its customers live gains as much as an office does.
  Ridings are public boundaries and say nothing political about the
  workspace.
- `map.read` uses the same roles as `person.read`: owners, admins and
  staff. Volunteers see no map, as they see no people outside their lists.
- Choosing the workspace's own riding is `tenant.update`: owners and
  admins.

## The choices already made

- **Geocoder: self-hosted, open data, in ca-central-1.** See "The
  geocoder" below for how.
- **Map tiles: one PMTiles file in S3 ca-central-1.** It holds the
  Protomaps basemap (OpenStreetMap, ODbL), cut to Canada. The browser
  draws it with MapLibre GL.

## The geocoder

What the open-source options need:

- **Pelias** would match addresses best. It loads the government's
  open addresses and OpenStreetMap. But it runs on a self-managed
  Elasticsearch 7, which AWS no longer offers as a managed service. That
  means one more cluster to run and patch.
- **Nominatim** runs on PostgreSQL, but it loads only OpenStreetMap. It
  cannot load Statistics Canada's Open Database of Addresses, which
  covers many addresses OpenStreetMap lacks.

**Recommended: Writ's own small geocoder, in PostGIS, behind a Go
interface (`geo.Geocoder`).** It needs no new service, and Pelias or
Nominatim can replace it later behind the same interface.

- Reference data, loaded by an operator tool (`cmd/geodata`), not by the
  API. It goes into tables with no tenant, readable by the API role and
  writable only by `writ_owner`:
  - **Address points:** Statistics Canada's Open Database of Addresses
    (Open Government Licence – Canada) and OpenStreetMap's address points
    for Canada (ODbL). About 15 million rows, each with a civic number,
    street, municipality, province and point. They are normalised the way
    `contacts` normalises a household's address.
  - **Postal areas:** Statistics Canada's forward sortation area boundary
    file (Statistics Canada Open Licence). It holds the first three
    characters of each postal code and their area.
- Matching a household, best first:
  1. The same civic number, street and municipality in the address
     points. Precision `address`.
  2. The same street and municipality, at the nearest civic number on
     that street. Precision `street`.
  3. The centre of the postal code's forward sortation area. Precision
     `postal_area`. Good enough for a riding in most cities, not in the
     country.
  4. Otherwise no point, shown as "not placed".
- Each point keeps its precision and the date of the data that placed
  it. The map and the riding filter say how many people are not placed.
- The data's licences (attribution for OpenStreetMap and Statistics
  Canada) are shown on the map and in decision 0075.

## Boundaries

- **Table `electoral_districts`** holds reference data, with no tenant.
  Each row has:
  - its boundary set: a level (federal, or provincial with a province),
    a name and the date it took effect, such as "Federal 2023
    Representation Order", in force from 2025;
  - the district's code and its names in English and French;
  - a PostGIS polygon.
- Old sets are kept after a redistribution. Each workspace uses one set
  per level, the latest unless it pins one.
- **First set: federal, 2023 Representation Order** (343 districts,
  Elections Canada through open.canada.ca). Provincial sets are added one
  agency at a time, once each licence is checked. The tool loads GeoJSON
  converted from each agency's shapefile.
- **The workspace's riding:** an owner or admin chooses theirs in
  Settings, from their level and province (decision 0066), and can
  change it. A campaign or office then sees it drawn on the map. A
  workspace without a level chooses none.

## Placing households (River jobs)

- **Table `household_points`** (module `geo`, tenant-scoped, forced
  RLS, cross-tenant tests). Each row has the household, its point, its
  precision, the address it was made from (a hash, so a changed address
  is noticed) and when it was made.
- `geo.place_household` runs whenever a household is made or its address
  changes. Contacts calls a hook in the same transaction, as merge hooks
  do. The job places the household and records which district of each
  set contains the point.
- `geo.backfill` places every household a workspace has without a
  point: once when the feature arrives, and after new reference data is
  loaded.
- Nothing leaves the database: the matching is SQL against the
  reference tables.
- `purge erase` and `purge retention` delete a household's point with the
  household.

## The map

- Web: `/app/map`, a sidebar section (`map`, beside Contacts) that a
  workspace may hide.
- **Layers:** people (by household), or open cases (by the person's
  household). Each is shown as numbered clusters, or as a heat map.
- **Filters:** tag, list, language and consent for people; topic,
  status and assignee for cases. These are the filters the lists and
  case lists already use, so the counts agree.
- **Riding outline:** the workspace's riding is drawn on top, and any
  district can be looked up by clicking it.
- **Data:** `POST /v1/tenants/{tenant_id}/map/points` takes a bounding
  box, a zoom and the filters, and returns cells: a point and a count,
  made by PostGIS (`ST_SnapToGrid`). Up close it returns one cell per
  household with its people's ids, linked to their pages. The filters go
  in a POST body, as search text does.
- **Tiles:** `GET /v1/map-tiles/{z}/{x}/{y}` is public and
  rate-limited. The API reads the tile from the PMTiles file in S3, so
  the bucket stays private. Tiles hold only OpenStreetMap data, never a
  workspace's. The browser loads them directly from the API, as public
  forms do. Points come through a server action, since the browser
  never holds the user's token.
- Fonts and map symbols for the style are served by the web app.

## Lists and exports

- **List filter:** `riding` (a district's id) joins the saved filter.
  Contacts asks `geo` for the household ids in that district through
  its Go interface, then filters `ListPeople` by them.
- **Export column:** "Riding", the district of the workspace's level, in
  the file's language. Empty when the household is not placed.

## Infrastructure

- PostgreSQL gains the PostGIS extension (migration). The local and test
  images become `postgis/postgis` for PostgreSQL 18. RDS supports
  PostGIS.
- S3 gains a private bucket for the basemap, with Terraform. Locally,
  `MAP_TILES_FILE` points at a small extract of one city.
- `cmd/geodata` loads addresses, postal areas and boundaries as
  `writ_owner`. It is run by a person, like `cmd/purge`, and the steps
  go in a runbook.
- No new service runs. The reference tables add roughly 5 GB to the
  database. The basemap is a single file of about 10 GB.

## Two pull requests

1. **Places and ridings:** PostGIS, the reference tables, `cmd/geodata`
   and its runbook, `household_points`, the jobs, the workspace's riding
   setting, the list filter and the export column. A riding name also
   appears on the person page.
2. **The map:** the tiles endpoint, the points endpoint, the map page,
   the S3 bucket in Terraform and decision 0075.

## Tests

- **Database:** cross-tenant reads and writes on `household_points`. The
  reference tables are readable but not writable by `writ_app`.
- **Geocoder:** each precision, with a handful of fictional streets
  loaded as reference data in the test. Unit numbers and French street
  types are matched. A typo'd street falls back to its postal area.
- **End-to-end:**
  - a household is placed after it is made and moved when its address
    changes;
  - a list filtered by riding;
  - the export column;
  - map cells for each layer and filter;
  - a volunteer gets 404.
- **Web:** roles, en/fr keys, and that the map page's requests carry no
  personal data to the tiles endpoint.

## Not in this change

- Turf (polling divisions), walk lists and canvassing routes.
- Drawing an area on the map to make a list.
- Street-level matching from OpenStreetMap roads (interpolation).
- A heat map of mailings or donations.
- Showing other workspaces' or public data (census, election results).

## Before launch

- An operator loads the reference data in staging (runbook).
- Each provincial boundary set's licence is checked before it is
  loaded.
- The OpenStreetMap attribution is reviewed (ODbL).
