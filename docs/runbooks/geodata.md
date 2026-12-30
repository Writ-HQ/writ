# Loading map data

Writ places households on a map and in ridings with its own geocoder
(decision 0075). It needs three kinds of open data, loaded by an operator
with `cmd/geodata`. Nothing here is personal data, and no address ever
leaves Writ.

| What | Where from | Licence |
|---|---|---|
| Address points | Statistics Canada, Open Database of Addresses (one CSV per province) | the licence shown on the download page; record it with `-licence` |
| Address points (to fill gaps) | OpenStreetMap, exported to CSV | Open Database Licence (ODbL): Writ must credit OpenStreetMap wherever it shows them |
| Postal areas (first three characters of a postal code) | Statistics Canada, forward sortation area boundary file | Statistics Canada Open Licence |
| Federal ridings | Elections Canada, 2023 Representation Order (open.canada.ca) | Open Government Licence – Canada |

Provincial ridings come from each province's elections agency, under its
own licence. Check that licence before loading one, and add it to this
table.

## Before you start

- A machine with the repository, Go, and `ogr2ogr` (GDAL) to convert
  shapefiles.
- `DATABASE_URL` for **writ_owner**. The reference tables accept changes
  from no other role. In staging, the owner URL is the `owner-url`
  secret; run the tool from a machine that can reach the database.
- The database has PostGIS: the role script (`api/db/initdb/01-roles.sh`)
  creates it. If migration 00086 says PostGIS is not installed, run the
  role script again as the database admin (staging: step 5 of
  docs/runbooks/staging.md).

Each load prints how many rows it loaded and skipped. A row is skipped
when it has no civic number, no street, no place, or coordinates outside
Canada. A few skipped rows are normal; most of a file skipped means the
columns were not recognised.

## In AWS (staging, production)

The databases are private, so the tool runs there as a one-off task,
`writ-<env>-geodata` (Terraform `geodata.tf`): `/geodata` from the API
image, as writ_owner. `-file` takes an https address, and a `.zip` is
read whole, its largest `.csv` or GeoJSON file used. So:

- **Addresses:** give Statistics Canada's own download, such as
  `https://www150.statcan.gc.ca/n1/en/pub/46-26-0001/2021001/ODA_ON_v1.zip`.
  Nothing passes through your machine.
- **Boundaries:** convert the shapefile on your machine (steps 1 and 2:
  `ogr2ogr`, or the `ghcr.io/osgeo/gdal` image), upload the result to the
  files bucket under `geodata/`, and give a presigned link:
  `aws s3 presign s3://<files bucket>/geodata/fed2023.geojsonseq --expires-in 3600`.
  The task needs no access to the bucket. The link is a secret for that
  hour; the task never prints it. Delete the files afterwards.

Run each load with the API's network settings, the subcommand and its
flags as the command:

```sh
NET=$(aws ecs describe-services --region ca-central-1 --cluster writ-staging \
  --services writ-staging-api --query 'services[0].networkConfiguration' --output json)
aws ecs run-task --region ca-central-1 --cluster writ-staging \
  --task-definition writ-staging-geodata --launch-type FARGATE \
  --network-configuration "$NET" \
  --overrides '{"containerOverrides":[{"name":"geodata","command":["addresses","-file","https://...ODA_PE_v1.zip","-province","PE","-name","Open Database of Addresses, Prince Edward Island","-source","https://www.statcan.gc.ca/en/lode/databases/oda","-licence","Open Government Licence - Canada"]}]}'
```

It prints what it loaded and skipped to its log group, and exits 0 when
done. A load that fails partway deletes the data set it started, rows
and all, so run it again whole. `["list"]` as the command prints every
set of addresses and postal areas with its id and rows, and
`["remove","-data-set","<id>"]` deletes one (households placed from it
are placed again within ten minutes).

Statistics Canada's addresses hold some postal codes that are not ones
(`V8W1AA`); those rows keep their points without a postal code. The database must be running (staging's working hours).

## 1. Federal ridings

Download the 2023 Representation Order boundary file (shapefile) from
open.canada.ca. Look at its fields first, because names change between
releases:

```sh
ogrinfo -so FED_CA_2023_EN.shp FED_CA_2023_EN
```

Convert it to longitude and latitude, one feature per line:

```sh
ogr2ogr -f GeoJSONSeq -t_srs EPSG:4326 fed2023.geojsonseq ED_CF.shp
```

Load it, naming the fields you saw (here the riding number and its
English and French names, as Elections Canada's file of September 2026,
`FederalElectoralDistricts_SHP.zip`, names them; earlier files used
FED_NUM and ED_NAMEF):

```sh
cd api
go run ./cmd/geodata districts -file ../fed2023.geojsonseq -level federal \
  -name-en "Federal ridings (2023 Representation Order)" \
  -name-fr "Circonscriptions fédérales (Décret de représentation de 2023)" \
  -effective 2025-04-28 \
  -code-property ED_CF_NUM -name-en-property ED_NAMEE -name-fr-property CF_NOMF \
  -source "https://open.canada.ca/data/en/dataset/18bf3ea7-1940-46ec-af52-9ba3f77ed708" \
  -licence "Open Government Licence - Canada"
```

Expect 343 loaded. `-effective` is the first election the boundaries
apply to. Loading the same level and date again replaces the ridings'
names and shapes; a redistribution is loaded as a new set, with its own
date, and the old one stays.

For a provincial set, add `-level provincial -province ON` (or the
province's code) and that province's field names.

## 2. Postal areas

Download Statistics Canada's forward sortation area boundary file, then:

```sh
ogr2ogr -f GeoJSONSeq -t_srs EPSG:4326 fsa.geojsonseq lfsa000b21a_e.shp
cd api
go run ./cmd/geodata postal-areas -file ../fsa.geojsonseq -code-property CFSAUID \
  -name "Forward sortation areas (2021 Census)" \
  -source "https://www12.statcan.gc.ca/census-recensement/2021/geo/sip-pis/boundary-limites/index2021-eng.cfm" \
  -licence "Statistics Canada Open Licence"
```

Expect about 1,600 loaded.

## 3. Address points

Download a province's file from the Open Database of Addresses and
unzip it. Then:

```sh
cd api
go run ./cmd/geodata addresses -file ../ODA_ON_v1.csv -province ON \
  -name "Open Database of Addresses, Ontario" \
  -source "https://www.statcan.gc.ca/en/lode/databases/oda" \
  -licence "<the licence on the download page>" -published 2024-06-01
```

`-province` is used for rows that do not say their own. Large provinces
take a few minutes.

To fill gaps with OpenStreetMap, export its address points to a CSV with
the columns `latitude`, `longitude`, `addr:housenumber`, `addr:street`,
`addr:city`, `addr:province` and `addr:postcode`, and load it the same
way with `-licence "ODbL"`. Credit OpenStreetMap on the map page.

## 4. Afterwards

The worker places every household again after any load, within ten
minutes (job `geo.place`, one per workspace). To check, open a person
with an address: the household card says the riding and how the address
was placed.

If many households say "placed only by its postal area" or "could not
place", the address data is thin there. Load more (OpenStreetMap, or a
municipal file under an open licence), or plan the move to Pelias that
decision 0075 describes.

## 5. The basemap

The map page's streets and place names come from one PMTiles file:
Protomaps' basemap (OpenStreetMap data, ODbL), cut to Canada, about
21 GB (build of 2026-12-29). The API reads it in ranges and serves the tiles itself
(decision 0075); the bucket stays private.

1. Make the file on a machine with room for it, with the `pmtiles`
   tool from Protomaps, from the latest daily build listed at
   maps.protomaps.com/builds:

   ```sh
   pmtiles extract https://build.protomaps.com/<build>.pmtiles basemap.pmtiles \
     --bbox=-141.1,41.6,-52.5,83.2 --maxzoom=15
   ```

2. In Terraform, set `map_tiles_enabled = true` for the environment and
   let a person apply it. The bucket's name is the output
   `map_tiles_bucket`.
   The apply registers an API task definition with Terraform's own
   placeholder image, so the settings reach the API with the next
   deploy (it puts the current image on the latest revision). Upload the
   file first, then run the deploy workflow.
3. Upload it under the key the API reads:

   ```sh
   aws s3 cp basemap.pmtiles s3://<map_tiles_bucket>/basemap.pmtiles --region ca-central-1
   ```

4. The API opens the file on the first tile asked for. To check, open
   Map in the web app: streets show behind the counts. Without the file
   the map shows counts on grey and says the background is not set up.

Staging has a smaller file (about 1.3 GB), quick to make on a home
connection: all of Canada to zoom 10, and streets (zooms 11 to 15) only
around the 33 cities in `basemap-cities.geojson`. Elsewhere the map is
grey past zoom 10. Production should have the full file.

```sh
B=https://build.protomaps.com/<build>.pmtiles
pmtiles extract $B canada.pmtiles --bbox=-141.1,41.6,-52.5,83.2 --maxzoom=10
pmtiles extract $B cities.pmtiles --region=docs/runbooks/basemap-cities.geojson \
  --minzoom=11 --maxzoom=15
pmtiles merge canada.pmtiles cities.pmtiles basemap.pmtiles
```

To update it, upload a new file over the old one, then restart the
API's tasks at once (force a new deployment of the ECS service): each
task keeps the directory of the file it first opened, so until it
restarts it reads the new file at the old offsets and its tiles are
wrong.

## Local development

The whole of Canada is too big for a laptop (about 21 GB), so build a
smaller file in three parts and merge them:

1. Canada as far as zoom 7.
2. A region a few degrees around your city, at zooms 8 to 11.
3. The city itself, at zooms 12 to 15.

For example, for Ottawa:

```sh
B=https://build.protomaps.com/<build>.pmtiles
pmtiles extract $B canada.pmtiles --bbox=-141.1,41.6,-52.5,83.2 --maxzoom=7
pmtiles extract $B region.pmtiles --bbox=-79,43.5,-73,47 --minzoom=8 --maxzoom=11
pmtiles extract $B city.pmtiles --bbox=-76.1,45.25,-75.5,45.55 --minzoom=12 --maxzoom=15
pmtiles merge canada.pmtiles region.pmtiles city.pmtiles basemap.pmtiles
```

This comes to about 115 MB (build of 2026-12-14). Add `--dry-run` to
an extract to see its size first. Once it is built, set
`MAP_TILES_FILE=/path/to/basemap.pmtiles` in `.env` and restart the API.
Without the file the map page works on grey.

The city part must go to zoom 15. The web app asks for tiles down to
zoom 15 and enlarges them beyond it, so a file that stops sooner loses
its streets when zoomed in. Zoomed in further than a part goes, the
map is grey: past zoom 7 outside the region, past zoom 11 outside the
city. Only the full file has streets everywhere.


The local database is PostgreSQL 18 with PostGIS, built from
`api/db/postgres/Dockerfile`. A database made before PostGIS (the old
`postgres:18-alpine` image) has to be made again, because the role
script runs only when the volume is new and the two images sort text
differently:

```sh
docker compose rm -sf postgres
docker volume rm writ_postgres-data
make db-up migrate
make demo-seed   # if you use the demo data
```

This deletes everything in the local Writ database. Zitadel's own
database is separate and is kept.
