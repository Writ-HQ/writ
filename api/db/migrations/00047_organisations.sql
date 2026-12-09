-- +goose Up

-- Owned by the contacts module (decision 0049): organisations, the people
-- linked to them, and relationships between people.
--
-- Every table is tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from any of them: removing something sets
-- deleted_at, and only the purge tool deletes rows. Links carry tenant_id
-- in their foreign keys, so a row can only point at a row of its own
-- tenant. Names, contact details, notes and roles are personal data:
-- never log them.

-- An organisation: an employer, a business, a community group, a school.
-- Two may share a name (there are many St. Mary's).
CREATE TABLE organisations (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200 AND name = btrim(name)),
	email      text CHECK (length(email) BETWEEN 3 AND 320 AND email = btrim(email)),
	-- E.164, as for people.
	phone      text CHECK (phone ~ '^\+[1-9][0-9]{6,14}$'),
	website    text CHECK (length(website) BETWEEN 1 AND 300 AND website ~ '^https?://'),
	notes      text NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT organisations_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE INDEX organisations_list_order ON organisations (tenant_id, lower(name), id) WHERE deleted_at IS NULL;

-- Who is linked to which organisation, and as what ("Volunteer
-- coordinator"). Unlinking sets deleted_at; linking again adds a row.
CREATE TABLE person_organisations (
	id              uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id       uuid NOT NULL REFERENCES tenants (id),
	person_id       uuid NOT NULL,
	organisation_id uuid NOT NULL,
	role            text NOT NULL DEFAULT '' CHECK (length(role) <= 100 AND role = btrim(role)),
	deleted_at      timestamptz,
	created_at      timestamptz NOT NULL DEFAULT now(),
	updated_at      timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT person_organisations_person_fkey FOREIGN KEY (tenant_id, person_id)
		REFERENCES people (tenant_id, id),
	CONSTRAINT person_organisations_organisation_fkey FOREIGN KEY (tenant_id, organisation_id)
		REFERENCES organisations (tenant_id, id)
);

CREATE UNIQUE INDEX person_organisations_key ON person_organisations (person_id, organisation_id)
	WHERE deleted_at IS NULL;
CREATE INDEX person_organisations_organisation ON person_organisations (organisation_id)
	WHERE deleted_at IS NULL;

-- A relationship between two people of the tenant. Read it as "person is
-- the <kind> of other": a parent, a caregiver. The kinds that read the
-- same both ways (partner, sibling, relative, friend, colleague) are
-- stored with the smaller id first, which the contacts module ensures, so
-- the unique index finds the same pair whichever way it was entered.
CREATE TABLE person_relationships (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	person_id  uuid NOT NULL,
	other_id   uuid NOT NULL,
	kind       text NOT NULL CHECK (kind IN ('partner', 'parent', 'sibling', 'relative', 'caregiver', 'friend', 'colleague')),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT person_relationships_not_self CHECK (person_id <> other_id),
	CONSTRAINT person_relationships_symmetric_order CHECK (
		kind IN ('parent', 'caregiver') OR person_id < other_id
	),
	CONSTRAINT person_relationships_person_fkey FOREIGN KEY (tenant_id, person_id)
		REFERENCES people (tenant_id, id),
	CONSTRAINT person_relationships_other_fkey FOREIGN KEY (tenant_id, other_id)
		REFERENCES people (tenant_id, id)
);

CREATE UNIQUE INDEX person_relationships_key ON person_relationships (person_id, other_id, kind)
	WHERE deleted_at IS NULL;
CREATE INDEX person_relationships_other ON person_relationships (other_id) WHERE deleted_at IS NULL;

CREATE TRIGGER organisations_set_updated_at BEFORE UPDATE ON organisations
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER person_organisations_set_updated_at BEFORE UPDATE ON person_organisations
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER person_relationships_set_updated_at BEFORE UPDATE ON person_relationships
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE organisations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organisations FORCE ROW LEVEL SECURITY;
ALTER TABLE person_organisations ENABLE ROW LEVEL SECURITY;
ALTER TABLE person_organisations FORCE ROW LEVEL SECURITY;
ALTER TABLE person_relationships ENABLE ROW LEVEL SECURITY;
ALTER TABLE person_relationships FORCE ROW LEVEL SECURITY;

CREATE POLICY organisations_tenant_isolation ON organisations
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY person_organisations_tenant_isolation ON person_organisations
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY person_relationships_tenant_isolation ON person_relationships
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON organisations, person_organisations, person_relationships TO writ_app;

-- +goose Down
DROP TABLE person_relationships;
DROP TABLE person_organisations;
DROP TABLE organisations;
