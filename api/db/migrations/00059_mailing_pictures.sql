-- +goose Up
-- A mailing's picture (decision 0052): one JPEG, shown above the text and
-- sent inside each email, never loaded from a server. Kept under the
-- tenant's mailings folder; its id is in its key, so a new picture is a
-- new file. Described in each language; empty marks it as decoration.

ALTER TABLE mailings
	ADD COLUMN picture_id uuid,
	ADD COLUMN picture_key text,
	ADD COLUMN picture_width integer CHECK (picture_width > 0),
	ADD COLUMN picture_height integer CHECK (picture_height > 0),
	ADD COLUMN picture_alt_en text NOT NULL DEFAULT '' CHECK (length(picture_alt_en) <= 300 AND picture_alt_en !~ '[[:cntrl:]]'),
	ADD COLUMN picture_alt_fr text NOT NULL DEFAULT '' CHECK (length(picture_alt_fr) <= 300 AND picture_alt_fr !~ '[[:cntrl:]]'),
	ADD CONSTRAINT mailings_picture_whole CHECK (
		(picture_id IS NULL AND picture_key IS NULL AND picture_width IS NULL AND picture_height IS NULL)
		OR (picture_id IS NOT NULL AND picture_key IS NOT NULL AND picture_width IS NOT NULL AND picture_height IS NOT NULL)),
	ADD CONSTRAINT mailings_picture_key_is_its_own CHECK (
		picture_key IS NULL OR picture_key = 'tenants/' || tenant_id || '/mailings/' || picture_id || '.jpg');

-- +goose Down
ALTER TABLE mailings
	DROP CONSTRAINT mailings_picture_key_is_its_own,
	DROP CONSTRAINT mailings_picture_whole,
	DROP COLUMN picture_alt_fr,
	DROP COLUMN picture_alt_en,
	DROP COLUMN picture_height,
	DROP COLUMN picture_width,
	DROP COLUMN picture_key,
	DROP COLUMN picture_id;
