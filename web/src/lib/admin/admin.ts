// The admin panel's wording (decision 0075). The actions are the ones
// api/internal/adminlog names; a test reads that file and fails when one
// is missing here.

export const ADMIN_ACTIONS = [
  "account.locked",
  "account.unlocked",
  "workspace.billing_set",
  "mailing.review_approved",
  "mailing.review_refused",
] as const;

export type AdminAction = (typeof ADMIN_ACTIONS)[number];

/** The message key for an action, or null for one this version does not word. */
export function adminActionKey(action: string): string | null {
  return (ADMIN_ACTIONS as readonly string[]).includes(action) ? action.replace(".", "__") : null;
}

/** The admin panel's tabs, in order, with where each goes. */
export const ADMIN_TABS = [
  { key: "overview", href: "/app/admin" },
  { key: "reviews", href: "/app/admin/reviews" },
  { key: "activity", href: "/app/admin/activity" },
] as const;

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
