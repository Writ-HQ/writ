-- +goose Up

-- Owned by the webhooks module (decision 0059): the addresses a workspace
-- has Writ tell about what happens, and each delivery to them.
--
-- Both tables are tenant-scoped and under forced row-level security.
-- writ_app may not DELETE from them: an endpoint is removed with
-- deleted_at, and the purge removes old deliveries and removed endpoints.

CREATE TABLE webhook_endpoints (
	id                    uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id             uuid NOT NULL REFERENCES tenants (id),
	url                   text NOT NULL CHECK (length(url) BETWEEN 9 AND 2000 AND url ~ '^https?://'),
	description           text NOT NULL DEFAULT '' CHECK (length(description) <= 200 AND description !~ '[[:cntrl:]]'),
	events                text[] NOT NULL CHECK (cardinality(events) BETWEEN 1 AND 20),
	include_personal_data boolean NOT NULL DEFAULT false,
	-- The signing secret, sealed with WEBHOOK_SECRET_KEY (AES-GCM, bound
	-- to the tenant and the endpoint), so the database alone cannot sign.
	secret_sealed         bytea NOT NULL,
	created_by            uuid REFERENCES users (id),
	paused_at             timestamptz,
	deleted_at            timestamptz,
	created_at            timestamptz NOT NULL DEFAULT now(),
	updated_at            timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT webhook_endpoints_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE INDEX webhook_endpoints_live ON webhook_endpoints (tenant_id, id DESC) WHERE deleted_at IS NULL;

CREATE TRIGGER webhook_endpoints_set_updated_at BEFORE UPDATE ON webhook_endpoints
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One event for one endpoint. data holds ids (and a consent channel),
-- never personal data; what the endpoint answered is not kept, only its
-- status code.
CREATE TABLE webhook_deliveries (
	id              uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id       uuid NOT NULL,
	endpoint_id     uuid NOT NULL,
	event_type      text NOT NULL CHECK (event_type ~ '^[a-z_]+\.[a-z_]+$'),
	data            jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(data) = 'object'),
	occurred_at     timestamptz NOT NULL,
	status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'succeeded', 'failed')),
	attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
	response_status integer CHECK (response_status BETWEEN 100 AND 599),
	error           text CHECK (error IN ('timeout', 'connection_failed', 'address_not_allowed', 'redirect', 'endpoint_removed', 'endpoint_paused')),
	last_attempt_at timestamptz,
	delivered_at    timestamptz,
	created_at      timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT webhook_deliveries_endpoint_fkey FOREIGN KEY (tenant_id, endpoint_id) REFERENCES webhook_endpoints (tenant_id, id)
);

CREATE INDEX webhook_deliveries_list ON webhook_deliveries (tenant_id, endpoint_id, id DESC);
CREATE INDEX webhook_deliveries_age ON webhook_deliveries (tenant_id, created_at);

CREATE TRIGGER webhook_deliveries_set_updated_at BEFORE UPDATE ON webhook_deliveries
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE webhook_endpoints ENABLE ROW LEVEL SECURITY;
ALTER TABLE webhook_endpoints FORCE ROW LEVEL SECURITY;
ALTER TABLE webhook_deliveries ENABLE ROW LEVEL SECURITY;
ALTER TABLE webhook_deliveries FORCE ROW LEVEL SECURITY;

CREATE POLICY webhook_endpoints_tenant_isolation ON webhook_endpoints
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY webhook_deliveries_tenant_isolation ON webhook_deliveries
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON webhook_endpoints, webhook_deliveries TO writ_app;

-- The retention purge removes deliveries after 30 days, and endpoints
-- removed that long ago once they have none (decision 0021).
CREATE POLICY webhook_endpoints_purge ON webhook_endpoints
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());
CREATE POLICY webhook_deliveries_purge ON webhook_deliveries
	FOR DELETE TO writ_owner USING (tenant_id = current_tenant_id() AND purging());

-- +goose Down
DROP TABLE webhook_deliveries;
DROP TABLE webhook_endpoints;
