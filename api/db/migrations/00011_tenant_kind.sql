-- +goose Up

-- What kind of organisation a tenant is (docs/decisions/0008):
--
--   office    the constituency office of an elected member, at any level
--             of government
--   campaign  a candidate's campaign, a riding association or another
--             partisan organisation
--   advocacy  an advocacy group or a nonprofit
--
-- Office data and campaign data must never mix, so every tenant says which
-- it is. Tenants that exist already were created for the office pilot and
-- become offices. There is no default afterwards: every new tenant must
-- name its kind.
ALTER TABLE tenants ADD COLUMN kind text NOT NULL DEFAULT 'office'
	CHECK (kind IN ('office', 'campaign', 'advocacy'));
ALTER TABLE tenants ALTER COLUMN kind DROP DEFAULT;

-- The kind never changes. Turning an office into a campaign would carry
-- its people and cases across the line this column exists to draw, so the
-- table refuses it from every role, including its owner and superusers,
-- as audit_log refuses changes. An organisation that really changes kind
-- gets a new tenant.
-- +goose StatementBegin
CREATE FUNCTION tenants_reject_kind_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'a tenant''s kind cannot be changed'
		USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER tenants_kind_is_fixed
	BEFORE UPDATE ON tenants
	FOR EACH ROW
	WHEN (OLD.kind IS DISTINCT FROM NEW.kind)
	EXECUTE FUNCTION tenants_reject_kind_change();

-- +goose Down
DROP TRIGGER tenants_kind_is_fixed ON tenants;
DROP FUNCTION tenants_reject_kind_change();
ALTER TABLE tenants DROP COLUMN kind;
