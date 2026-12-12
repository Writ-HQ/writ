import type { components } from "../api/schema.gen";

// The admin panel's wording (decision 0075). The actions are the ones
// api/internal/adminlog names; a test reads that file and fails when one
// is missing here.

export const ADMIN_ACTIONS = [
  "account.locked",
  "account.unlocked",
  "workspace.billing_set",
  "workspace.suspended",
  "workspace.unsuspended",
  "mailing.review_approved",
  "mailing.review_refused",
] as const;

export type AdminAction = (typeof ADMIN_ACTIONS)[number];

/** The message key for an action, or null for one this version does not word. */
export function adminActionKey(action: string): string | null {
  return (ADMIN_ACTIONS as readonly string[]).includes(action) ? action.replace(".", "__") : null;
}

/** The admin panel's sections in the sidebar, in order, with where each goes and its icon (a 16-unit path). */
export const ADMIN_TABS = [
  { key: "overview", href: "/app/admin", d: "M2 13.5h12M4 11V8M8 11V3.5M12 11V6" },
  { key: "workspaces", href: "/app/admin/workspaces", d: "M2.5 2.5h4.5v4.5H2.5zM9 2.5h4.5v4.5H9zM2.5 9h4.5v4.5H2.5zM9 9h4.5v4.5H9z" },
  { key: "reviews", href: "/app/admin/reviews", d: "M2 4h12v8.5H2zM2 4l6 4.5L14 4" },
  { key: "activity", href: "/app/admin/activity", d: "M8 2.5a5.5 5.5 0 1 1 0 11 5.5 5.5 0 0 1 0-11zM8 5v3l2 1.5" },
] as const;

/** Whether a path (without its locale) is in the admin panel. */
export function inAdminPanel(path: string): boolean {
  return path === "/app/admin" || path.startsWith("/app/admin/");
}

/** Which tab a path (without its locale) belongs to: the longest match. */
export function activeAdminTab(path: string): (typeof ADMIN_TABS)[number]["key"] | null {
  const hit = [...ADMIN_TABS].reverse().find((t) => path === t.href || path.startsWith(`${t.href}/`));
  return hit?.key ?? null;
}

/**
 * How the admin panel shows a time: on Toronto's clock, saying so, as
 * admins work across Canada's time zones. Intl refuses timeZoneName with
 * dateStyle, so the parts are named one by one.
 */
export const ADMIN_TIME = {
  year: "numeric",
  month: "short",
  day: "numeric",
  hour: "numeric",
  minute: "2-digit",
  timeZone: "America/Toronto",
  timeZoneName: "short",
} as const satisfies Intl.DateTimeFormatOptions;

export const WORKSPACE_KINDS = ["office", "campaign", "advocacy", "charity", "business"] as const satisfies readonly components["schemas"]["TenantKind"][];
export const BILLING_STATUSES = ["comped", "trial", "active", "past_due", "ended"] as const satisfies readonly components["schemas"]["BillingStatus"][];

/** The workspace list's filters as the URL carries them. */
export type WorkspaceFilters = {
  q?: string;
  kind?: (typeof WORKSPACE_KINDS)[number];
  billing_status?: (typeof BILLING_STATUSES)[number];
  suspended?: boolean;
  cursor?: string;
};

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

/**
 * Reads the workspace list's filters from the URL, keeping only values the
 * API takes: a search of at most 100 characters, a known kind and plan,
 * and suspended as "yes" or "no".
 */
export function workspaceFilters(sp: Record<string, string | string[] | undefined>): WorkspaceFilters {
  const out: WorkspaceFilters = {};
  const q = one(sp.q)?.trim();
  if (q && [...q].length <= 100) out.q = q;
  const kind = one(sp.kind);
  if ((WORKSPACE_KINDS as readonly string[]).includes(kind ?? "")) out.kind = kind as WorkspaceFilters["kind"];
  const plan = one(sp.plan);
  if ((BILLING_STATUSES as readonly string[]).includes(plan ?? "")) out.billing_status = plan as WorkspaceFilters["billing_status"];
  const suspended = one(sp.suspended);
  if (suspended === "yes" || suspended === "no") out.suspended = suspended === "yes";
  const after = one(sp.after);
  if (after) out.cursor = after;
  return out;
}

/** The filters as URL parameters again, for the pager; the cursor is the pager's own. */
export function workspaceFilterParams(f: WorkspaceFilters): URLSearchParams {
  const p = new URLSearchParams();
  if (f.q) p.set("q", f.q);
  if (f.kind) p.set("kind", f.kind);
  if (f.billing_status) p.set("plan", f.billing_status);
  if (f.suspended !== undefined) p.set("suspended", f.suspended ? "yes" : "no");
  return p;
}
