-- +goose Up

-- Owned by the breaches module (decision 0070): a workspace's record of
-- each breach of its people's personal information, reported or not, and
-- the steps it took. The fields follow what PIPEDA's Breach of Security
-- Safeguards Regulations ask a report and a record to hold.
--
-- Tenant-scoped, under forced row-level security. A breach record must be
-- kept (PIPEDA: 24 months from the day the organisation decides a breach
-- happened), so writ_app may not DELETE it and it has no deleted_at; the
-- purge tool does not remove it either. Free text may name people: never
-- log it.
CREATE TABLE breaches (
	id                       uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id                uuid NOT NULL REFERENCES tenants (id),
	-- Numbered per tenant, from 1.
	number                   integer NOT NULL CHECK (number > 0),
	title                    text NOT NULL CHECK (
		length(title) BETWEEN 1 AND 200 AND title = btrim(title) AND title !~ '[[:cntrl:]]'
	),
	status                   text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),

	-- What happened, and its cause if known.
	circumstances            text NOT NULL DEFAULT '' CHECK (length(circumstances) <= 5000),
	-- The day, or the period, it happened; either may be unknown.
	occurred_from            date,
	occurred_to              date,
	discovered_on            date NOT NULL,

	-- What information, and how many people.
	information              text[] NOT NULL DEFAULT '{}' CHECK (information <@ ARRAY[
		'names', 'contact_details', 'addresses', 'dates_of_birth', 'case_notes', 'health', 'financial',
		'government_id', 'donations', 'other'
	]::text[]),
	information_notes        text NOT NULL DEFAULT '' CHECK (length(information_notes) <= 2000),
	people_count             integer CHECK (people_count BETWEEN 0 AND 100000000),
	people_count_exact       boolean NOT NULL DEFAULT false,
	-- The export that leaked, if one did.
	export_id                uuid,

	-- The assessment of a real risk of significant harm.
	encrypted                text CHECK (encrypted IN ('yes', 'no', 'unknown')),
	recovered                text CHECK (recovered IN ('yes', 'no', 'unknown')),
	malicious                text CHECK (malicious IN ('yes', 'no', 'unknown')),
	sensitivity              text CHECK (sensitivity IN ('low', 'medium', 'high')),
	misuse_likelihood        text CHECK (misuse_likelihood IN ('low', 'medium', 'high')),
	-- The owner's decision; NULL is not decided yet.
	real_risk                boolean,
	assessment_notes         text NOT NULL DEFAULT '' CHECK (length(assessment_notes) <= 5000),
	assessed_by              uuid REFERENCES users (id),
	assessed_at              timestamptz,

	-- What was done to reduce the harm.
	steps_taken              text NOT NULL DEFAULT '' CHECK (length(steps_taken) <= 5000),

	-- Reporting and telling people.
	commissioner             text CHECK (commissioner IN ('federal', 'quebec', 'alberta', 'british_columbia', 'other', 'none')),
	commissioner_reported_on date,
	people_notified_on       date,
	notified_how             text[] NOT NULL DEFAULT '{}' CHECK (notified_how <@ ARRAY[
		'email', 'mail', 'phone', 'in_person', 'public_notice'
	]::text[]),
	contact_name             text NOT NULL DEFAULT '' CHECK (length(contact_name) <= 200 AND contact_name !~ '[[:cntrl:]]'),
	contact_email            text NOT NULL DEFAULT '' CHECK (length(contact_email) <= 254 AND contact_email !~ '[[:cntrl:]]'),

	reported_by              uuid REFERENCES users (id),
	closed_at                timestamptz,
	closed_by                uuid REFERENCES users (id),
	created_at               timestamptz NOT NULL DEFAULT now(),
	updated_at               timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT breaches_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT breaches_tenant_number_key UNIQUE (tenant_id, number),
	CONSTRAINT breaches_export_fkey FOREIGN KEY (tenant_id, export_id) REFERENCES exports (tenant_id, id),
	CONSTRAINT breaches_days_sensible CHECK (
		discovered_on BETWEEN date '2000-01-01' AND date '2999-12-31'
		AND (occurred_from IS NULL OR occurred_from BETWEEN date '2000-01-01' AND date '2999-12-31')
		AND (occurred_to IS NULL OR occurred_to BETWEEN date '2000-01-01' AND date '2999-12-31')
		AND (commissioner_reported_on IS NULL OR commissioner_reported_on BETWEEN date '2000-01-01' AND date '2999-12-31')
		AND (people_notified_on IS NULL OR people_notified_on BETWEEN date '2000-01-01' AND date '2999-12-31')
	),
	CONSTRAINT breaches_period_in_order CHECK (occurred_from IS NULL OR occurred_to IS NULL OR occurred_from <= occurred_to),
	CONSTRAINT breaches_assessed_together CHECK ((real_risk IS NULL) = (assessed_at IS NULL)),
	CONSTRAINT breaches_closed_together CHECK ((status = 'closed') = (closed_at IS NOT NULL)),
	CONSTRAINT breaches_closed_by_only_when_closed CHECK (closed_at IS NOT NULL OR closed_by IS NULL),
	-- A closed breach has a decision.
	CONSTRAINT breaches_closed_decided CHECK (status = 'open' OR real_risk IS NOT NULL)
);

-- Open breaches first, then the latest.
CREATE INDEX breaches_list ON breaches (tenant_id, (status = 'closed'), number DESC);

CREATE TRIGGER breaches_set_updated_at BEFORE UPDATE ON breaches
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE breaches ENABLE ROW LEVEL SECURITY;
ALTER TABLE breaches FORCE ROW LEVEL SECURITY;

CREATE POLICY breaches_tenant_isolation ON breaches
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON breaches TO writ_app;

-- A breach's history: who did each step, and when. Insert-only.
CREATE TABLE breach_events (
	id         uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id  uuid NOT NULL REFERENCES tenants (id),
	breach_id  uuid NOT NULL,
	actor_id   uuid REFERENCES users (id),
	action     text NOT NULL CHECK (action IN (
		'reported', 'changed', 'assessed', 'commissioner_reported', 'people_notified', 'closed', 'reopened'
	)),
	-- For 'changed': which parts, by name, never their values.
	parts      text[] NOT NULL DEFAULT '{}' CHECK (parts <@ ARRAY[
		'details', 'affected', 'assessment', 'steps', 'notifying'
	]::text[]),
	created_at timestamptz NOT NULL DEFAULT now(),
	updated_at timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT breach_events_breach_fkey FOREIGN KEY (tenant_id, breach_id) REFERENCES breaches (tenant_id, id)
);

CREATE INDEX breach_events_breach ON breach_events (breach_id, id);

ALTER TABLE breach_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE breach_events FORCE ROW LEVEL SECURITY;

CREATE POLICY breach_events_tenant_select ON breach_events FOR SELECT
	USING (tenant_id = current_tenant_id());
CREATE POLICY breach_events_tenant_insert ON breach_events FOR INSERT
	WITH CHECK (tenant_id = current_tenant_id());

-- No UPDATE or DELETE: breach_events is insert-only.
GRANT SELECT, INSERT ON breach_events TO writ_app;

-- The email telling a workspace's owners that a breach was reported is an
-- automatic send of kind breach, at most once per breach and owner.
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review', 'breach'));

-- +goose Down
DELETE FROM automatic_sends WHERE kind = 'breach';
ALTER TABLE automatic_sends DROP CONSTRAINT automatic_sends_kind_check;
ALTER TABLE automatic_sends ADD CONSTRAINT automatic_sends_kind_check
	CHECK (kind IN ('welcome', 'birthday', 'case_quiet', 'membership_ending', 'trial', 'review'));
DROP TABLE breach_events;
DROP TABLE breaches;
