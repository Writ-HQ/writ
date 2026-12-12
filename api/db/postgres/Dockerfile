# PostgreSQL 18 with PostGIS, for local development and tests (decision
# 0075). The official postgis/postgis images are built for amd64 only;
# this one builds on Apple silicon and Graviton too, from the PostgreSQL
# project's own packages. Deployed environments use RDS, which has
# PostGIS built in.
#
# Keep the major version in step with infra/modules/database (RDS).
FROM postgres:18-trixie

RUN apt-get update \
	&& apt-get install -y --no-install-recommends postgresql-18-postgis-3 \
	&& rm -rf /var/lib/apt/lists/*
