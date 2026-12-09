-- +goose Up
-- Signup forms become landing pages (decision 0045): a longer
-- introduction, a thank-you message shown once someone confirms, and one
-- picture with its description in each language. The picture is kept as a
-- fresh JPEG under the tenant's forms folder; its id is in its key, so a
-- new picture is a new file.

ALTER TABLE signup_forms DROP CONSTRAINT signup_forms_intro_en_check;
ALTER TABLE signup_forms DROP CONSTRAINT signup_forms_intro_fr_check;
ALTER TABLE signup_forms ADD CONSTRAINT signup_forms_intro_en_check CHECK (length(intro_en) <= 8000);
ALTER TABLE signup_forms ADD CONSTRAINT signup_forms_intro_fr_check CHECK (length(intro_fr) <= 8000);

ALTER TABLE signup_forms
	ADD COLUMN thanks_en text NOT NULL DEFAULT '' CHECK (length(thanks_en) <= 1000),
	ADD COLUMN thanks_fr text NOT NULL DEFAULT '' CHECK (length(thanks_fr) <= 1000),
	ADD COLUMN picture_id uuid,
	ADD COLUMN picture_key text,
	ADD COLUMN picture_width integer CHECK (picture_width > 0),
	ADD COLUMN picture_height integer CHECK (picture_height > 0),
	ADD COLUMN picture_alt_en text NOT NULL DEFAULT '' CHECK (length(picture_alt_en) <= 300 AND picture_alt_en !~ '[[:cntrl:]]'),
	ADD COLUMN picture_alt_fr text NOT NULL DEFAULT '' CHECK (length(picture_alt_fr) <= 300 AND picture_alt_fr !~ '[[:cntrl:]]'),
	ADD CONSTRAINT signup_forms_picture_whole CHECK (
		(picture_id IS NULL AND picture_key IS NULL AND picture_width IS NULL AND picture_height IS NULL)
		OR (picture_id IS NOT NULL AND picture_key IS NOT NULL AND picture_width IS NOT NULL AND picture_height IS NOT NULL)),
	ADD CONSTRAINT signup_forms_picture_key_is_its_own CHECK (
		picture_key IS NULL OR picture_key = 'tenants/' || tenant_id || '/forms/' || picture_id || '.jpg');

-- +goose Down
ALTER TABLE signup_forms
	DROP CONSTRAINT signup_forms_picture_key_is_its_own,
	DROP CONSTRAINT signup_forms_picture_whole,
	DROP COLUMN picture_alt_fr,
	DROP COLUMN picture_alt_en,
	DROP COLUMN picture_height,
	DROP COLUMN picture_width,
	DROP COLUMN picture_key,
	DROP COLUMN picture_id,
	DROP COLUMN thanks_fr,
	DROP COLUMN thanks_en;
ALTER TABLE signup_forms DROP CONSTRAINT signup_forms_intro_en_check;
ALTER TABLE signup_forms DROP CONSTRAINT signup_forms_intro_fr_check;
ALTER TABLE signup_forms ADD CONSTRAINT signup_forms_intro_en_check CHECK (length(intro_en) <= 2000);
ALTER TABLE signup_forms ADD CONSTRAINT signup_forms_intro_fr_check CHECK (length(intro_fr) <= 2000);
