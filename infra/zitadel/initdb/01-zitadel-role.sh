#!/bin/sh
# Creates the role Zitadel connects as and gives it Zitadel's database
# (Zitadel's "manual provisioning", decision 0033). The same script runs:
#
#   * locally, once, as the bootstrap superuser, when the local Zitadel's
#     Postgres container is first initialised (docker-compose.yml);
#   * in AWS, as the one-off zitadel-bootstrap-db task connecting as the
#     RDS admin, which is not a superuser (docs/runbooks/zitadel.md).
#
# It is safe to run again: the role is kept and its password reset to the
# value given, which is how the password is rotated.
#
#   zitadel  owns the database and creates its schemas (`zitadel init
#            zitadel`). Not a superuser; cannot create databases or roles.
#
# Connection settings other than the user and database (host, password,
# TLS) come from the standard PG* environment variables.
set -eu

: "${ZITADEL_DB_PASSWORD:?ZITADEL_DB_PASSWORD must be set}"

psql -v ON_ERROR_STOP=1 \
	--username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
	-v password="$ZITADEL_DB_PASSWORD" <<'EOSQL'
SELECT NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'zitadel') AS create_role
\gset
-- The attributes are set at creation only: changing them later needs a
-- superuser, which the RDS admin is not.
\if :create_role
	CREATE ROLE zitadel LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
\endif

ALTER ROLE zitadel PASSWORD :'password';

-- A user who is not a superuser may only give an object to a role it is a
-- member of, so membership is granted for the statements below and removed
-- again at the end.
GRANT zitadel TO CURRENT_USER;

REVOKE ALL ON DATABASE :"DBNAME" FROM PUBLIC;
REVOKE ALL ON SCHEMA public FROM PUBLIC;

-- The schema first: once the database has changed hands, a non-superuser
-- no longer has any say over its public schema.
ALTER SCHEMA public OWNER TO zitadel;
ALTER DATABASE :"DBNAME" OWNER TO zitadel;

-- The current user keeps CONNECT, and nothing else, so that this script
-- can be run again.
GRANT CONNECT ON DATABASE :"DBNAME" TO CURRENT_USER;

REVOKE zitadel FROM CURRENT_USER;
EOSQL
