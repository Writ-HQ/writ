import type { components } from "../api/schema.gen";
import { toBilling, type Billing } from "./billing";
import type { Role } from "./roles";
import { DEFAULT_TIME_ZONE, isTimeZone, type TimeZone } from "./time-zone";

// A workspace is a tenant the user belongs to: an office, a campaign, an
// advocacy group, a charity or a business. Its kind decides its packs
// (decision 0048), which the API sends with it. The API takes the tenant from each request's path; the
// web app remembers which one the user is working in with a cookie, checked
// against the user's own tenants on every request.

export type Tenant = components["schemas"]["Tenant"];
export type TenantKind = components["schemas"]["TenantKind"];
export type Pack = components["schemas"]["Pack"];
/** A section a workspace may choose to show or hide (decision 0066). */
export type ChosenSection = components["schemas"]["Section"];

export type Workspace = {
  id: string;
  name: string;
  kind: TenantKind;
  packs: readonly Pack[];
  role: Role;
  timeZone: TimeZone;
  /** The one language of every email Writ sends for the workspace (decision 0093). */
  emailLanguage: EmailLanguage;
  /** Whether an owner or admin hid the getting-started checklist on the overview, for everyone. */
  checklistHidden: boolean;
  /** Comped or on a trial, and whether the trial has ended (decision 0064). */
  billing: Billing;
  /** The sections the workspace chose to show; null for every one (decision 0066). */
  sections: readonly ChosenSection[] | null;
};

/** The languages a workspace's emails from Writ can be in. */
export const EMAIL_LANGUAGES = ["en", "fr"] as const;
export type EmailLanguage = (typeof EMAIL_LANGUAGES)[number];

export function isEmailLanguage(v: unknown): v is EmailLanguage {
  return v === "en" || v === "fr";
}

/** Not secret: a tenant id, which the API checks on every request anyway. */
export const WORKSPACE_COOKIE = "writ-workspace";

/** A year: switching is rare, and a stale or foreign id is simply ignored. */
export const WORKSPACE_COOKIE_MAX_AGE = 365 * 24 * 60 * 60;

/**
 * A tenant as a workspace. An API older than time zones sends no
 * time_zone (and one could send a zone this app does not list yet): the
 * workspace is then on the default, Eastern, as every tenant was before,
 * rather than on no zone at all, which would format times in UTC. One
 * older than packs sends none: the workspace then has none, so it sees
 * only the shared core. One older than billing sends none: the workspace
 * is then comped, as every one was. One older than sections sends none:
 * the workspace then shows every section.
 */
export function toWorkspace(t: Tenant): Workspace {
  const zone: unknown = t.time_zone;
  const packs: unknown = t.packs;
  const chosen: unknown = t.sections;
  return {
    id: t.id,
    name: t.name,
    kind: t.kind,
    packs: Array.isArray(packs) ? t.packs : [],
    role: t.role,
    timeZone: isTimeZone(zone) ? zone : DEFAULT_TIME_ZONE,
    emailLanguage: t.default_locale === "fr" ? "fr" : "en",
    checklistHidden: t.checklist_hidden === true,
    billing: toBilling(t.billing),
    sections: Array.isArray(chosen) ? t.sections : null,
  };
}

/**
 * The workspace to work in: the one remembered, if the user still belongs
 * to it, or else the first. Null for someone in none yet.
 */
export function pickWorkspace(
  workspaces: readonly Workspace[],
  remembered: string | undefined,
): Workspace | null {
  return workspaces.find((w) => w.id === remembered) ?? workspaces[0] ?? null;
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** True for an id of the shape the API gives. */
export function isId(value: unknown): value is string {
  return typeof value === "string" && UUID.test(value);
}
