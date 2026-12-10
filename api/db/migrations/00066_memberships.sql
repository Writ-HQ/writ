-- +goose Up

-- Owned by the memberships module (decision 0062): the kinds of
-- membership a workspace offers, each person's memberships (person_memberships;
-- "memberships" is the team's table), and every
-- term of them.
--
-- All three are tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from them: a type is archived, a membership is
-- cancelled or deleted (deleted_at), and terms are never changed. Only
-- the purge tool deletes rows. Notes may name people: never log them.

-- A kind of membership, such as Student or Family. Its name is shown to
-- members, in English, French or both. term_months NULL is for life;
-- price_cents NULL is free.
CREATE TABLE membership_types (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	name_en     text CHECK (length(name_en) BETWEEN 1 AND 100 AND name_en = btrim(name_en) AND name_en !~ '[[:cntrl:]]'),
	name_fr     text CHECK (length(name_fr) BETWEEN 1 AND 100 AND name_fr = btrim(name_fr) AND name_fr !~ '[[:cntrl:]]'),
	term_months smallint CHECK (term_months IN (1, 3, 6, 12, 24)),
	price_cents bigint CHECK (price_cents BETWEEN 100 AND 10000000),
	archived_at timestamptz,
	created_by  uuid REFERENCES users (id),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT membership_types_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT membership_types_named CHECK (name_en IS NOT NULL OR name_fr IS NOT NULL)
);

-- A person's membership of one type: at most one live one per person and
-- type. joined_on is the start of its first term, NULL while it waits for
-- its first payment (pending). ends_on is the end of its latest term (a
-- day on the tenant's clock, the last day it holds), NULL for life or
-- while pending. Whether it is active, ending or lapsed is worked out
-- from ends_on and today.
CREATE TABLE person_memberships (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	person_id    uuid NOT NULL,
	type_id      uuid NOT NULL,
	joined_on    date,
	ends_on      date,
	cancelled_at timestamptz,
	cancelled_by uuid REFERENCES users (id),
	created_by   uuid REFERENCES users (id),
	deleted_at   timestamptz,
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT person_memberships_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT person_memberships_person_fkey FOREIGN KEY (tenant_id, person_id) REFERENCES people (tenant_id, id),
	CONSTRAINT person_memberships_type_fkey FOREIGN KEY (tenant_id, type_id) REFERENCES membership_types (tenant_id, id),
	CONSTRAINT person_memberships_days_sensible CHECK (
		joined_on BETWEEN date '1900-01-01' AND date '2999-12-31' AND (ends_on IS NULL OR ends_on >= joined_on)),
	CONSTRAINT person_memberships_ends_after_joining CHECK (joined_on IS NOT NULL OR ends_on IS NULL),
	CONSTRAINT person_memberships_cancelled_by_only_when_cancelled CHECK (cancelled_at IS NOT NULL OR cancelled_by IS NULL)
);

CREATE UNIQUE INDEX person_memberships_one_per_type ON person_memberships (tenant_id, person_id, type_id) WHERE deleted_at IS NULL;
CREATE INDEX person_memberships_list ON person_memberships (tenant_id, id) WHERE deleted_at IS NULL;
CREATE INDEX person_memberships_ending ON person_memberships (tenant_id, ends_on) WHERE deleted_at IS NULL AND cancelled_at IS NULL;
CREATE INDEX person_memberships_person ON person_memberships (person_id);
CREATE INDEX person_memberships_deleted ON person_memberships (deleted_at) WHERE deleted_at IS NOT NULL;

-- Each term of a membership, as recorded: never changed. paid_by says how:
-- through a payment link (payment_id, at most one term for each payment),
-- by hand, or free.
CREATE TABLE membership_terms (
	id            uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id     uuid NOT NULL REFERENCES tenants (id),
	membership_id uuid NOT NULL,
	starts_on     date NOT NULL,
	ends_on       date,
	paid_by       text NOT NULL CHECK (paid_by IN ('payment', 'cash', 'cheque', 'etransfer', 'other', 'free')),
	payment_id    uuid,
	amount_cents  bigint CHECK (amount_cents BETWEEN 1 AND 10000000),
	note          text NOT NULL DEFAULT '' CHECK (length(note) <= 500),
	recorded_by   uuid REFERENCES users (id),
	created_at    timestamptz NOT NULL DEFAULT now(),
	updated_at    timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT membership_terms_membership_fkey FOREIGN KEY (tenant_id, membership_id) REFERENCES person_memberships (tenant_id, id),
	CONSTRAINT membership_terms_once_per_payment UNIQUE (tenant_id, payment_id),
	CONSTRAINT membership_terms_payment_when_paid CHECK ((paid_by = 'payment') = (payment_id IS NOT NULL)),
	CONSTRAINT membership_terms_days_sensible CHECK (
		starts_on BETWEEN date '1900-01-01' AND date '2999-12-31' AND (ends_on IS NULL OR ends_on >= starts_on))
);

CREATE INDEX membership_terms_membership ON membership_terms (membership_id, starts_on DESC, id DESC);

CREATE TRIGGER membership_types_set_updated_at BEFORE UPDATE ON membership_types
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER person_memberships_set_updated_at BEFORE UPDATE ON person_memberships
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE membership_types ENABLE ROW LEVEL SECURITY;
ALTER TABLE membership_types FORCE ROW LEVEL SECURITY;
ALTER TABLE person_memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE person_memberships FORCE ROW LEVEL SECURITY;
ALTER TABLE membership_terms ENABLE ROW LEVEL SECURITY;
ALTER TABLE membership_terms FORCE ROW LEVEL SECURITY;

CREATE POLICY membership_types_tenant_isolation ON membership_types
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY person_memberships_tenant_isolation ON person_memberships
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY membership_terms_tenant_isolation ON membership_terms
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON membership_types, person_memberships TO writ_app;
-- Terms are never changed once recorded, except when merging people
-- moves them to the membership kept.
GRANT SELECT, INSERT ON membership_terms TO writ_app;
GRANT UPDATE (membership_id) ON membership_terms TO writ_app;

-- +goose Down
DROP TABLE membership_terms;
DROP TABLE person_memberships;
DROP TABLE membership_types;
