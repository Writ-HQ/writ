-- +goose Up

-- Auto-replies on a connected Facebook Page or Instagram account
-- (docs/decisions/0041). Owned by the social module. One row per account,
-- made the first time an owner or admin saves its settings:
--
--   - the instant reply, sent once when someone first writes;
--   - the away message, sent when someone writes outside the office's
--     hours, at most once a day in a conversation.
--
-- Each is written in English, French or both; both are sent together
-- when both are written, since Writ rarely knows a new sender's language.
-- Hours are on the tenant's clock (tenants.time_zone): days are ISO
-- weekdays (1 Monday to 7 Sunday), and opens is before closes (no hours
-- past midnight). Settings, not personal data.
CREATE TABLE social_auto_replies (
	id          uuid PRIMARY KEY DEFAULT uuidv7(),
	tenant_id   uuid NOT NULL REFERENCES tenants (id),
	account_id  uuid NOT NULL,
	instant_on  boolean NOT NULL DEFAULT false,
	instant_en  text CHECK (length(instant_en) BETWEEN 1 AND 900 AND btrim(instant_en) <> ''),
	instant_fr  text CHECK (length(instant_fr) BETWEEN 1 AND 900 AND btrim(instant_fr) <> ''),
	away_on     boolean NOT NULL DEFAULT false,
	away_en     text CHECK (length(away_en) BETWEEN 1 AND 900 AND btrim(away_en) <> ''),
	away_fr     text CHECK (length(away_fr) BETWEEN 1 AND 900 AND btrim(away_fr) <> ''),
	days        smallint[] NOT NULL DEFAULT '{1,2,3,4,5}'
		CHECK (days <@ '{1,2,3,4,5,6,7}'::smallint[] AND array_position(days, NULL) IS NULL),
	opens       time NOT NULL DEFAULT '09:00',
	closes      time NOT NULL DEFAULT '17:00',
	updated_by  uuid NOT NULL REFERENCES users (id),
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now(),
	CONSTRAINT social_auto_replies_tenant_id_id_key UNIQUE (tenant_id, id),
	CONSTRAINT social_auto_replies_one_per_account UNIQUE (account_id),
	CONSTRAINT social_auto_replies_account_fkey FOREIGN KEY (tenant_id, account_id) REFERENCES social_accounts (tenant_id, id),
	CONSTRAINT social_auto_replies_hours CHECK (opens < closes),
	CONSTRAINT social_auto_replies_instant_written CHECK (NOT instant_on OR instant_en IS NOT NULL OR instant_fr IS NOT NULL),
	CONSTRAINT social_auto_replies_away_written CHECK (NOT away_on OR away_en IS NOT NULL OR away_fr IS NOT NULL)
);

CREATE TRIGGER social_auto_replies_set_updated_at BEFORE UPDATE ON social_auto_replies
	FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE social_auto_replies ENABLE ROW LEVEL SECURITY;
ALTER TABLE social_auto_replies FORCE ROW LEVEL SECURITY;

CREATE POLICY social_auto_replies_tenant_isolation ON social_auto_replies
	USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, UPDATE ON social_auto_replies TO writ_app;

-- Which auto-reply a message is: written by no one on the team.
ALTER TABLE social_messages
	ADD COLUMN auto_reply text CHECK (auto_reply IN ('instant', 'away')),
	ADD CONSTRAINT social_messages_auto_reply_unsigned
		CHECK (auto_reply IS NULL OR (direction = 'out' AND sent_by IS NULL));

-- When the conversation was last sent an auto-reply: at most one a day.
ALTER TABLE social_threads ADD COLUMN auto_replied_at timestamptz;

-- +goose Down
ALTER TABLE social_threads DROP COLUMN auto_replied_at;
ALTER TABLE social_messages
	DROP CONSTRAINT social_messages_auto_reply_unsigned,
	DROP COLUMN auto_reply;
DROP TABLE social_auto_replies;
