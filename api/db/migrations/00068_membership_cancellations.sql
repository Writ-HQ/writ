-- +goose Up

-- Owned by the memberships module (decision 0062): every cancellation of
-- a membership, as it happened. person_memberships.cancelled_at says only
-- whether a membership is cancelled now (a renewal takes it back), so the
-- person's timeline reads its cancellations from here.
--
-- Tenant-scoped, under forced row-level security. writ_app may only add
-- rows, and move them to the membership kept when people are merged;
-- only the purge tool deletes them.
CREATE TABLE membership_cancellations (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	membership_id uuid NOT NULL,
	cancelled_at  timestamptz NOT NULL DEFAULT now(),
	cancelled_by  uuid REFERENCES users (id),
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT membership_cancellations_membership_fkey FOREIGN KEY (tenant_id, membership_id) REFERENCES person_memberships (tenant_id, id)
);

CREATE INDEX membership_cancellations_membership ON membership_cancellations (membership_id);

-- The memberships cancelled now. Row-level security is lifted from
-- person_memberships only for this copy, inside the migration's own
-- transaction.
ALTER TABLE person_memberships NO FORCE ROW LEVEL SECURITY;
INSERT INTO membership_cancellations (tenant_id, membership_id, cancelled_at, cancelled_by)
SELECT tenant_id, id, cancelled_at, cancelled_by FROM person_memberships WHERE cancelled_at IS NOT NULL;
ALTER TABLE person_memberships FORCE ROW LEVEL SECURITY;

ALTER TABLE membership_cancellations ENABLE ROW LEVEL SECURITY;
ALTER TABLE membership_cancellations FORCE ROW LEVEL SECURITY;

CREATE POLICY membership_cancellations_tenant_isolation ON membership_cancellations
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT ON membership_cancellations TO writ_app;
GRANT UPDATE (membership_id) ON membership_cancellations TO writ_app;

-- +goose Down
DROP TABLE membership_cancellations;
