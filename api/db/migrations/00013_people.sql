-- +goose Up

-- Owned by the contacts module: the people a tenant hears from, the
-- households they live in, and the tags the tenant puts on them
-- (docs/decisions/0012).
--
-- Every table is tenant-scoped, under forced row-level security, and
-- writ_app may not DELETE from any of them. Links between them carry
-- tenant_id in the foreign key, so a row can only ever point at a row of
-- its own tenant, whatever the code does.
--
-- Everything here except ids, codes and timestamps is personal data:
-- never log it.

-- A household is one postal address. The people who live there share it.
-- Households are never deleted: one nobody lives in any more is simply not
-- shown, and is found again if someone moves in.
CREATE TABLE households (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	line1       text NOT NULL CHECK (length(line1) BETWEEN 1 AND 200 AND line1 = btrim(line1)),
	line2       text CHECK (length(line2) BETWEEN 1 AND 200 AND line2 = btrim(line2)),
	city        text NOT NULL CHECK (length(city) BETWEEN 1 AND 100 AND city = btrim(city)),
	-- In Canada, the province or territory code. Elsewhere, the state or
	-- region as written, if any.
	region      text CHECK (length(region) BETWEEN 1 AND 100 AND region = btrim(region)),
	postal_code text CHECK (length(postal_code) BETWEEN 1 AND 20 AND postal_code = btrim(postal_code)),
	-- ISO 3166-1 alpha-2.
	country     text NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
	-- The address in a normalised form, computed by the contacts module:
	-- the same address typed twice gives the same key, so it finds the same
	-- household.
	address_key text NOT NULL CHECK (length(address_key) BETWEEN 1 AND 1000),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	-- The target of the tenant-carrying foreign keys below.
	CONSTRAINT households_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT households_address_key_key UNIQUE (tenant_id, address_key),
	-- region IS NOT NULL is written out: a CHECK whose result is NULL
	-- passes, and region IN (...) is NULL when region is.
	CONSTRAINT households_canadian_address CHECK (
		country <> 'CA'
		OR (
			region IS NOT NULL
			AND region IN ('AB', 'BC', 'MB', 'NB', 'NL', 'NS', 'NT', 'NU', 'ON', 'PE', 'QC', 'SK', 'YT')
			AND (postal_code IS NULL OR postal_code ~ '^[A-Z][0-9][A-Z] [0-9][A-Z][0-9]$')
		)
	)
);

CREATE TABLE people (
	id           uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id    uuid NOT NULL REFERENCES tenants (id),
	household_id uuid,
	-- Empty when not known. A person has at least a name, an email address
	-- or a phone number; the contacts module enforces that, since it spans
	-- tables.
	first_name   text NOT NULL DEFAULT '' CHECK (length(first_name) <= 100 AND first_name = btrim(first_name)),
	last_name    text NOT NULL DEFAULT '' CHECK (length(last_name) <= 100 AND last_name = btrim(last_name)),
	-- The language the person is written to in. NULL when not known.
	language     text CHECK (language IN ('en', 'fr')),
	deleted_at   timestamptz,
	created_at   timestamptz NOT NULL DEFAULT now(),
	updated_at   timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT people_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT people_household_fkey FOREIGN KEY (tenant_id, household_id)
		REFERENCES households (tenant_id, id)
);

-- The list order: by last name, then first name, with people who have no
-- last name at the end. The contacts module's list query uses exactly
-- these expressions.
CREATE INDEX people_list_order ON people (tenant_id, (last_name = ''), lower(last_name), lower(first_name), id)
	WHERE deleted_at IS NULL;
CREATE INDEX people_household ON people (household_id) WHERE deleted_at IS NULL;

-- A person's email addresses and phone numbers, in order: ordinal 0 is
-- the main one. Changing the list replaces the rows (deleted_at on the old
-- ones), so the rows of a list are always numbered from 0.
CREATE TABLE person_emails (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	person_id  uuid NOT NULL,
	email      text NOT NULL CHECK (length(email) BETWEEN 3 AND 320 AND email = btrim(email)),
	ordinal    smallint NOT NULL CHECK (ordinal BETWEEN 0 AND 4),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT person_emails_person_fkey FOREIGN KEY (tenant_id, person_id)
		REFERENCES people (tenant_id, id)
);

CREATE UNIQUE INDEX person_emails_ordinal_key ON person_emails (person_id, ordinal)
	WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX person_emails_email_key ON person_emails (person_id, lower(email))
	WHERE deleted_at IS NULL;
-- Finding people by address, for search now and matching later.
CREATE INDEX person_emails_lookup ON person_emails (tenant_id, lower(email))
	WHERE deleted_at IS NULL;

CREATE TABLE person_phones (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	person_id  uuid NOT NULL,
	-- E.164: a plus sign and up to 15 digits.
	number     text NOT NULL CHECK (number ~ '^\+[1-9][0-9]{6,14}$'),
	kind       text NOT NULL CHECK (kind IN ('mobile', 'home', 'work', 'other')),
	ordinal    smallint NOT NULL CHECK (ordinal BETWEEN 0 AND 4),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT person_phones_person_fkey FOREIGN KEY (tenant_id, person_id)
		REFERENCES people (tenant_id, id)
);

CREATE UNIQUE INDEX person_phones_ordinal_key ON person_phones (person_id, ordinal)
	WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX person_phones_number_key ON person_phones (person_id, number)
	WHERE deleted_at IS NULL;
CREATE INDEX person_phones_lookup ON person_phones (tenant_id, number)
	WHERE deleted_at IS NULL;

-- Labels a tenant puts on people. Names are unique in a tenant, ignoring
-- case.
CREATE TABLE tags (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 50 AND name = btrim(name)),
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT tags_tenant_id_id_key UNIQUE (tenant_id, id)
);

CREATE UNIQUE INDEX tags_name_key ON tags (tenant_id, lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX tags_list_order ON tags (tenant_id, lower(name), id) WHERE deleted_at IS NULL;

-- Which people carry which tags. Taking a tag off a person sets
-- deleted_at; putting it back adds a new row.
CREATE TABLE person_tags (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	person_id  uuid NOT NULL,
	tag_id     uuid NOT NULL,
	deleted_at timestamptz,
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT person_tags_person_fkey FOREIGN KEY (tenant_id, person_id)
		REFERENCES people (tenant_id, id),
	CONSTRAINT person_tags_tag_fkey FOREIGN KEY (tenant_id, tag_id)
		REFERENCES tags (tenant_id, id)
);

CREATE UNIQUE INDEX person_tags_key ON person_tags (person_id, tag_id) WHERE deleted_at IS NULL;
CREATE INDEX person_tags_tag ON person_tags (tag_id) WHERE deleted_at IS NULL;

CREATE TRIGGER households_set_updated_at BEFORE UPDATE ON households
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER people_set_updated_at BEFORE UPDATE ON people
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER person_emails_set_updated_at BEFORE UPDATE ON person_emails
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER person_phones_set_updated_at BEFORE UPDATE ON person_phones
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER tags_set_updated_at BEFORE UPDATE ON tags
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER person_tags_set_updated_at BEFORE UPDATE ON person_tags
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE households ENABLE ROW LEVEL SECURITY;
ALTER TABLE households FORCE ROW LEVEL SECURITY;
ALTER TABLE people ENABLE ROW LEVEL SECURITY;
ALTER TABLE people FORCE ROW LEVEL SECURITY;
ALTER TABLE person_emails ENABLE ROW LEVEL SECURITY;
ALTER TABLE person_emails FORCE ROW LEVEL SECURITY;
ALTER TABLE person_phones ENABLE ROW LEVEL SECURITY;
ALTER TABLE person_phones FORCE ROW LEVEL SECURITY;
ALTER TABLE tags ENABLE ROW LEVEL SECURITY;
ALTER TABLE tags FORCE ROW LEVEL SECURITY;
ALTER TABLE person_tags ENABLE ROW LEVEL SECURITY;
ALTER TABLE person_tags FORCE ROW LEVEL SECURITY;

-- The tenant's own rows, and nothing else, for every command.
CREATE POLICY households_tenant_isolation ON households
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY people_tenant_isolation ON people
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY person_emails_tenant_isolation ON person_emails
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY person_phones_tenant_isolation ON person_phones
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY tags_tenant_isolation ON tags
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY person_tags_tenant_isolation ON person_tags
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- No DELETE on any of them.
GRANT SELECT, INSERT, UPDATE ON households, people, person_emails, person_phones, tags, person_tags TO writ_app;

-- +goose Down
DROP TABLE person_tags;
DROP TABLE tags;
DROP TABLE person_phones;
DROP TABLE person_emails;
DROP TABLE people;
DROP TABLE households;
