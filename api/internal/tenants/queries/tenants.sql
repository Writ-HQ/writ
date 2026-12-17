-- tenants is under row-level security: a transaction sees the current
-- tenant and the tenants the current user is an active member of. Nothing
-- here works around that; each query says which helper it runs inside.

-- CreateTenant must run inside database.WithTenant with the new tenant's
-- id, chosen by the caller, as the tenant. Otherwise the new row is not
-- visible to RETURNING and the first membership cannot be added. The kind
-- is set here and never changes (migration 00011); so is the trial, which
-- only set_tenant_billing changes afterwards (migration 00070). Sections,
-- province and level of government are the setup's answers (migration
-- 00073); NULL sections are every section.
-- name: CreateTenant :one
INSERT INTO tenants (id, name, slug, kind, default_locale, time_zone, billing_status, trial_ends_at,
	sections, province, government_level)
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(slug), sqlc.arg(kind), sqlc.arg(default_locale), sqlc.arg(time_zone),
	sqlc.arg(billing_status), sqlc.narg(trial_ends_at), sqlc.narg(sections)::text[], sqlc.narg(province),
	sqlc.narg(government_level))
RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants
WHERE id = $1 AND deleted_at IS NULL;

-- ResolveTenantForCurrentUser is the membership check behind every
-- tenant-scoped request. It runs inside database.WithUser, before the
-- tenant is trusted, and returns a row only when the current user is an
-- active member of a tenant that has not been deleted. No row means "not
-- found", whatever the reason.
--
-- The membership conditions repeat what the tenants_member_select policy
-- already enforces: a user-only transaction cannot see a tenant without an
-- active, undeleted membership. They are written out so that this check
-- does not rest on the policy alone, and the policy does not rest on it.
-- The deleted-tenant condition is not in any policy and is enforced here
-- only.
-- name: ResolveTenantForCurrentUser :one
SELECT sqlc.embed(t), m.id AS member_id, m.role
FROM tenants t
JOIN memberships m ON m.tenant_id = t.id
WHERE t.id = $1
  AND m.user_id = current_user_id()
  AND m.status = 'active'
  AND m.deleted_at IS NULL
  AND t.deleted_at IS NULL;

-- ListTenantsForCurrentUser runs inside database.WithUser, before a tenant
-- is chosen. Oldest first: ids are UUIDv7, so id order is creation order,
-- and the id is the cursor. Pass the zero UUID for the first page.
-- name: ListTenantsForCurrentUser :many
SELECT sqlc.embed(t), m.id AS member_id, m.role
FROM tenants t
JOIN memberships m ON m.tenant_id = t.id
WHERE m.user_id = current_user_id()
  AND m.status = 'active'
  AND m.deleted_at IS NULL
  AND t.deleted_at IS NULL
  AND t.id > sqlc.arg(after)
ORDER BY t.id
LIMIT sqlc.arg(page_size);

-- UpdateTenant runs inside database.WithTenant. A NULL argument leaves
-- that column as it is.
-- name: UpdateTenant :one
UPDATE tenants
SET name           = COALESCE(sqlc.narg(name), name),
    default_locale = COALESCE(sqlc.narg(default_locale), default_locale),
    time_zone      = COALESCE(sqlc.narg(time_zone), time_zone),
    sections       = COALESCE(sqlc.narg(sections)::text[], sections),
    province       = COALESCE(sqlc.narg(province), province),
    government_level = COALESCE(sqlc.narg(government_level), government_level),
    -- Hiding keeps the first time it was hidden; showing again clears it.
    checklist_hidden_at = CASE
        WHEN sqlc.narg(checklist_hidden)::boolean IS NULL THEN checklist_hidden_at
        WHEN sqlc.narg(checklist_hidden)::boolean THEN COALESCE(checklist_hidden_at, now())
        ELSE NULL
    END
WHERE id = current_tenant_id() AND deleted_at IS NULL
RETURNING *;

-- name: UpdateTenantName :execrows
UPDATE tenants
SET name = $2
WHERE id = $1 AND deleted_at IS NULL;

-- LockCurrentTenant runs inside database.WithTenant and locks the current
-- tenant's row until the transaction ends. Every change to the team takes
-- this lock first, so changes in one tenant run one after another: two
-- owners demoting each other at the same moment cannot leave the tenant
-- with no owner. No row means the tenant has been deleted.
--
-- It is FOR NO KEY UPDATE, not FOR UPDATE: a team change never changes
-- the tenant's key, and the weaker lock does not stop the foreign-key
-- checks (FOR KEY SHARE) of rows written in the tenant meanwhile, such as
-- audit events. Under FOR UPDATE, a transaction holding a list row and
-- writing its audit event would wait for a removal that waits for that
-- list row (UnassignUser moves the list's assignees_version on): a
-- deadlock.
-- name: LockCurrentTenant :one
SELECT id FROM tenants
WHERE id = current_tenant_id() AND deleted_at IS NULL
FOR NO KEY UPDATE;

-- ShareCurrentTenantLock takes LockCurrentTenant's lock shared, until the
-- transaction ends: it waits for a team change in progress to commit,
-- and no team change can start until the transaction ends. A change that
-- relies on someone staying on the team (assigning them a list) takes it
-- before any other lock, as team changes do, so the two cannot deadlock.
-- No row means the tenant has been deleted.
-- name: ShareCurrentTenantLock :one
SELECT id FROM tenants
WHERE id = current_tenant_id() AND deleted_at IS NULL
FOR SHARE;

-- CurrentTenantKind is the kind of the tenant of the transaction.
-- name: CurrentTenantKind :one
SELECT kind FROM tenants WHERE id = current_tenant_id();

-- CurrentTenantTimeZone is the clock of the tenant of the transaction.
-- name: CurrentTenantTimeZone :one
SELECT time_zone FROM tenants WHERE id = current_tenant_id();

-- CurrentTenantLocale is the language the tenant of the transaction
-- chose for the email Writ sends for it, "en" or "fr".
-- name: CurrentTenantLocale :one
SELECT default_locale FROM tenants WHERE id = current_tenant_id();

-- CurrentTenantName is the name of the tenant of the transaction.
-- name: CurrentTenantName :one
SELECT name FROM tenants WHERE id = current_tenant_id();

-- CurrentTenantBilling is the billing of the tenant of the transaction.
-- name: CurrentTenantBilling :one
SELECT billing_status, trial_ends_at, grace_ends_at, suspended_at FROM tenants WHERE id = current_tenant_id();

-- SetTenantBilling runs inside database.WithUser as a platform
-- administrator; the function checks that and records it (migration 00070).
-- name: SetTenantBilling :one
SELECT set_tenant_billing(sqlc.arg(tenant_id)::uuid, sqlc.arg(status)::text, sqlc.narg(trial_ends_at)::timestamptz, sqlc.arg(reason)::text);

-- SetTenantSubscription runs inside database.WithSystem for the tenant,
-- for the billing module's subscription events (migration 00071).
-- name: SetTenantSubscription :one
SELECT set_tenant_subscription(sqlc.arg(status)::text, sqlc.narg(grace_ends_at)::timestamptz);

-- Workspace creations (decision 0067): the caller's own, through
-- row-level security on app.user_id.

-- LockWorkspaceCreations makes one person's creations wait for each
-- other, so two at once cannot both pass the day's limit.
-- name: LockWorkspaceCreations :exec
SELECT pg_advisory_xact_lock(hashtextextended('workspace_creations:' || current_user_id()::text, 0));

-- name: CountWorkspaceCreationsSince :one
SELECT count(*)::integer FROM workspace_creations WHERE user_id = current_user_id() AND created_at > sqlc.arg(since);

-- name: HadTrial :one
SELECT EXISTS (SELECT 1 FROM workspace_creations WHERE user_id = current_user_id() AND trial);

-- name: RecordWorkspaceCreation :exec
INSERT INTO workspace_creations (user_id, tenant_id, trial) VALUES (current_user_id(), sqlc.arg(tenant_id), sqlc.arg(trial));
