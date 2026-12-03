-- +goose Up

-- A tenant's clock: what "today" and "overdue" mean for its cases, and
-- the zone its screens show times in. Canadian zones only; Eastern until
-- an owner or admin changes it.
ALTER TABLE tenants ADD COLUMN time_zone text NOT NULL DEFAULT 'America/Toronto'
	CONSTRAINT tenants_time_zone_check CHECK (time_zone IN (
		'America/St_Johns', 'America/Halifax', 'America/Toronto', 'America/Winnipeg',
		'America/Regina', 'America/Edmonton', 'America/Vancouver', 'America/Whitehorse'
	));

-- +goose Down
ALTER TABLE tenants DROP COLUMN time_zone;
