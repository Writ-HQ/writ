-- +goose Up

-- Canada's places that keep standard time all year (decision 0030,
-- update 2026-12-03): Atikokan (Eastern Standard), Blanc-Sablon
-- (Atlantic Standard) and Creston (Mountain Standard; also British
-- Columbia's Peace River region). The list must match
-- tenants.TimeZones, the contract's TimeZone enum and the web app's;
-- TestTimeZonesMatchTheDatabase checks this constraint.
--
-- Numbered 00032: 00033 is taken by a change in flight.
ALTER TABLE tenants DROP CONSTRAINT tenants_time_zone_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_time_zone_check CHECK (time_zone IN (
	'America/St_Johns', 'America/Halifax', 'America/Blanc-Sablon', 'America/Toronto',
	'America/Atikokan', 'America/Winnipeg', 'America/Regina', 'America/Edmonton',
	'America/Creston', 'America/Vancouver', 'America/Whitehorse'
));

-- +goose Down

-- A tenant already on one of the three zones moves to the zone with the
-- same standard time, so the narrower check can return instead of failing:
-- Atikokan to Toronto, Blanc-Sablon to Halifax, Creston to Edmonton. Their
-- clocks then gain daylight time in summer, as they did before 00032; an
-- owner or admin chooses again after the migration is reapplied. No audit
-- event is written: this is an operator's rollback, not a tenant's change.
--
-- tenants is under forced row-level security, which binds writ_owner too;
-- it is lifted for this one statement, inside the migration's transaction,
-- so the update reaches every tenant.
ALTER TABLE tenants NO FORCE ROW LEVEL SECURITY;
UPDATE tenants SET time_zone = CASE time_zone
	WHEN 'America/Atikokan' THEN 'America/Toronto'
	WHEN 'America/Blanc-Sablon' THEN 'America/Halifax'
	WHEN 'America/Creston' THEN 'America/Edmonton'
END
WHERE time_zone IN ('America/Atikokan', 'America/Blanc-Sablon', 'America/Creston');
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
ALTER TABLE tenants DROP CONSTRAINT tenants_time_zone_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_time_zone_check CHECK (time_zone IN (
	'America/St_Johns', 'America/Halifax', 'America/Toronto', 'America/Winnipeg',
	'America/Regina', 'America/Edmonton', 'America/Vancouver', 'America/Whitehorse'
));
