-- +goose Up
-- Two more kinds of tenant (decision 0048): a registered charity and a
-- business. The kind still never changes (the trigger from migration 00011
-- stays), and decides the tenant's packs (api/internal/tenants/packs.go).
ALTER TABLE tenants DROP CONSTRAINT tenants_kind_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_kind_check
	CHECK (kind IN ('office', 'campaign', 'advocacy', 'charity', 'business'));

-- +goose Down
-- Fails while a charity or business tenant exists: such a tenant cannot be
-- turned into another kind, and is never deleted by a migration.
ALTER TABLE tenants DROP CONSTRAINT tenants_kind_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_kind_check
	CHECK (kind IN ('office', 'campaign', 'advocacy'));
