import type { components } from "../api/schema.gen";
import type { Role } from "./roles";
import type { TimeZone } from "./time-zone";

// A workspace is a tenant the user belongs to: an office, a campaign or an
// advocacy group. The API takes the tenant from each request's path; the
// web app remembers which one the user is working in with a cookie, checked
// against the user's own tenants on every request.

export type Tenant = components["schemas"]["Tenant"];
export type TenantKind = components["schemas"]["TenantKind"];

export type Workspace = { id: string; name: string; kind: TenantKind; role: Role; timeZone: TimeZone };

/** Not secret: a tenant id, which the API checks on every request anyway. */
export const WORKSPACE_COOKIE = "writ-workspace";

/** A year: switching is rare, and a stale or foreign id is simply ignored. */
export const WORKSPACE_COOKIE_MAX_AGE = 365 * 24 * 60 * 60;

export function toWorkspace(t: Tenant): Workspace {
  return { id: t.id, name: t.name, kind: t.kind, role: t.role, timeZone: t.time_zone };
}

/**
 * The workspace to work in: the one remembered, if the user still belongs
 * to it, or else the first. Null for someone in none yet.
 */
export function pickWorkspace(workspaces: readonly Workspace[], remembered: string | undefined): Workspace | null {
  return workspaces.find((w) => w.id === remembered) ?? workspaces[0] ?? null;
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** True for an id of the shape the API gives. */
export function isId(value: unknown): value is string {
  return typeof value === "string" && UUID.test(value);
}
