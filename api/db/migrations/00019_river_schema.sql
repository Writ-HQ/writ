-- +goose Up

-- The background job queue, River, keeps its tables in a schema of its own
-- (docs/decisions/0019). River deletes finished jobs, and writ_app has no
-- DELETE anywhere in public; here it may, and only here.
--
-- River's own migrations (run by cmd/migrate after these, as writ_owner)
-- create the tables. The default privileges below give writ_app what River
-- needs on everything writ_owner creates in the schema. The tables have
-- no row-level security: a job's arguments name a tenant and ids, never
-- personal data, and the worker acts inside database.WithTenant.
CREATE SCHEMA river;

GRANT USAGE ON SCHEMA river TO writ_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA river GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO writ_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA river GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO writ_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA river GRANT EXECUTE ON FUNCTIONS TO writ_app;

-- +goose Down
DROP SCHEMA river CASCADE;
