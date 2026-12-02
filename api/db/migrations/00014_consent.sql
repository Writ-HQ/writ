-- +goose Up

-- Owned by the contacts module. Consent per person and channel, as a
-- history: every change is a new row, with how it was given (source),
-- when it happened, and who recorded it (docs/decisions/0013). A person's
-- consent on a channel is their latest row for it by occurred_at; with no
-- row it is not_asked.
--
-- Append-only, like audit_log: writ_app may only SELECT and INSERT, there
-- are policies for those two commands only, and so there is no
-- updated_at. The note is personal data: never log it.
CREATE TABLE consent_events (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	person_id   uuid NOT NULL,
	channel     text NOT NULL CHECK (channel IN ('email', 'sms', 'phone', 'mail')),
	status      text NOT NULL CHECK (status IN ('opted_in', 'opted_out', 'not_asked')),
	source      text NOT NULL CHECK (source IN (
		'signup_form', 'in_person', 'phone_call', 'email', 'letter', 'import', 'unsubscribe_link', 'other'
	)),
	note        text CHECK (length(note) BETWEEN 1 AND 500 AND note = btrim(note)),
	-- When the person gave or withdrew consent, which may be before it was
	-- recorded (a paper form typed in later). Never in the future.
	occurred_at timestamptz NOT NULL,
	-- NULL when the person did it themselves, through an unsubscribe link.
	recorded_by uuid REFERENCES users (id),
	created_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT consent_events_person_fkey FOREIGN KEY (tenant_id, person_id)
		REFERENCES people (tenant_id, id),
	CONSTRAINT consent_events_not_in_future CHECK (occurred_at <= created_at + interval '5 minutes')
);

-- The latest row per person and channel, and a person's history.
CREATE INDEX consent_events_latest ON consent_events (person_id, channel, occurred_at DESC, id DESC);

ALTER TABLE consent_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE consent_events FORCE ROW LEVEL SECURITY;

CREATE POLICY consent_events_tenant_select ON consent_events
	FOR SELECT USING (tenant_id = current_tenant_id());
CREATE POLICY consent_events_tenant_insert ON consent_events
	FOR INSERT WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT ON consent_events TO writ_app;

-- +goose Down
DROP TABLE consent_events;
