import { can, type Permission, type Role } from "../../lib/workspace/roles";
import type { ChosenSection, Pack } from "../../lib/workspace/workspace";

// The app's sections: their keys, paths and 16-unit icon paths, the
// permission a role needs to see each, and the pack a workspace needs for
// those that belong to one (decision 0048; the API checks both again).
// Shared by the sidebar (a client component) and the section pages
// (server).

/**
 * The sections, in sidebar order. The key is also the path segment. Those
 * with a group sit under its heading; Settings sits at the bottom.
 */
export const sections = [
  { key: "overview", href: "/app", d: "M2 13.5h12M4 11V8M8 11V3.5M12 11V6" },
  // Shown only once it is on in the workspace (decision 0102): see shell.tsx.
  { key: "ask", needs: "case.read", href: "/app/ask", d: "M2.5 3h11v8H7.5l-3 2.5V11h-2zM6.6 5.9a1.4 1.4 0 1 1 1.9 1.3c-.3.1-.5.4-.5.7M8 9.4v.1" },
  { key: "casework", needs: "case.read", href: "/app/casework", d: "M2.5 5.5h11v8h-11zM6 5.5V3.5h4v2M2.5 9h11" },
  { key: "tasks", needs: "person.read", href: "/app/tasks", d: "M3 3h10v10H3zM5.5 8.2l1.8 1.8L10.8 6.3" },
  { key: "contacts", needs: "list.read", href: "/app/contacts", d: "M6 7a2.25 2.25 0 1 0 0-4.5A2.25 2.25 0 0 0 6 7zM1.75 13.5c0-2.3 1.9-4 4.25-4s4.25 1.7 4.25 4M11 2.6a2.2 2.2 0 0 1 0 4.3M12.2 9.7c1.2.5 2 1.8 2 3.8" },
  {
    key: "team",
    needs: "tenant.read",
    href: "/app/team",
    d: "M6 7a2.25 2.25 0 1 0 0-4.5A2.25 2.25 0 0 0 6 7zM1.75 13.5c0-2.3 1.9-4 4.25-4 1 0 1.9.3 2.6.8M12 9v5M9.5 11.5h5",
  },
  { key: "map", needs: "map.read", href: "/app/map", d: "M2 4l4-1.5 4 1.5 4-1.5v9.5l-4 1.5-4-1.5-4 1.5zM6 2.5v9.5M10 4v9.5" },
  { key: "inbox", needs: "inbox.read", group: "social", href: "/app/inbox", d: "M2.5 3h11v8H7.5l-3 2.5V11h-2zM5.5 6h5M5.5 8h3" },
  { key: "replies", needs: "inbox.read", group: "social", href: "/app/replies", d: "M6.5 4L3 7.5 6.5 11M3 7.5h6.5a3.5 3.5 0 0 1 3.5 3.5v1.5" },
  { key: "posts", needs: "post.write", group: "social", href: "/app/posts", d: "M2.5 3.5h11v10h-11zM2.5 6.5h11M5.5 2v3M10.5 2v3M5.5 9.5h2M5.5 11.5h4" },
  { key: "email", needs: "mailing.write", group: "outreach", href: "/app/email", d: "M2 4h12v8.5H2zM2 4l6 4.5L14 4" },
  { key: "forms", needs: "form.read", group: "outreach", href: "/app/forms", d: "M3.5 3h9v10.5h-9zM6 1.75h4v2.5H6zM6 7.5h4M6 10h2.5" },
  {
    key: "events",
    needs: "event.read",
    group: "outreach",
    href: "/app/events",
    d: "M2.5 3.5h11v10h-11zM2.5 6.5h11M5.5 2v3M10.5 2v3M6 10l1.5 1.5L10.5 8.5",
  },
  {
    key: "petitions",
    needs: "petition.read",
    pack: "petitions",
    group: "outreach",
    href: "/app/petitions",
    d: "M3.5 2h9v12h-9zM5.5 5h5M5.5 7.5h5M5.5 11.5c.7-1 1.3-1 2 0s1.3 1 2 0",
  },
  { key: "payments", needs: "payment.read", pack: "payments", group: "outreach", href: "/app/payments", d: "M2 4h12v8.5H2zM2 7h12M4.5 10.5h3" },
  {
    key: "memberships",
    needs: "membership.read",
    pack: "nonprofit",
    group: "outreach",
    href: "/app/memberships",
    d: "M2 3.5h12v9H2zM5.5 8.25a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3zM3.5 10.75c.4-1.1 1.1-1.6 2-1.6s1.6.5 2 1.6M9.5 6.5h3M9.5 9h3",
  },
  {
    key: "shifts",
    needs: "shift.read",
    pack: "nonprofit",
    group: "outreach",
    href: "/app/shifts",
    d: "M2.5 3.5h11v10h-11zM2.5 6.5h11M5.5 2v3M10.5 2v3M8 8.5v2.25l1.5 1",
  },
  { key: "volunteers", needs: "member.read", group: "outreach", href: "/app/volunteers", d: "M8 13.5S2.5 10.4 2.5 6.6A2.9 2.9 0 0 1 8 5.2a2.9 2.9 0 0 1 5.5 1.4C13.5 10.4 8 13.5 8 13.5z" },
  {
    key: "integrations",
    needs: "person.read",
    href: "/app/integrations",
    d: "M6.5 9.5l3-3M5 8l-1.5 1.5a2.5 2.5 0 0 0 3.5 3.5L8.5 11.5M11 8l1.5-1.5A2.5 2.5 0 0 0 9 3L7.5 4.5",
  },
  {
    key: "settings",
    href: "/app/settings",
    vb: 24,
    d: "M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z",
  },
] as const;

// Every section's permission is one the role table knows, and its pack one
// the contract knows.
const checked: readonly { key: string; needs?: Permission; pack?: Pack }[] = sections;
void checked;

export type SectionKey = (typeof sections)[number]["key"];

export type Section = (typeof sections)[number];

/** The sections every workspace shows, whatever it chose (decision 0066). */
const alwaysShown: ReadonlySet<string> = new Set(["overview", "ask", "contacts", "team", "integrations", "settings"]);

/**
 * The sections a role sees: those it has the permission for, in a pack the
 * workspace has (or in none), that the workspace chose to show (null for
 * every one). With no role (the public preview) all; with no workspace
 * yet, only those that need nothing. Hiding a section only tidies the
 * sidebar: its pages still open for a role that may use them.
 */
export function visibleSections(role: Role | null | undefined, packs: readonly Pack[] = [], chosen: readonly ChosenSection[] | null = null): Section[] {
  if (role === undefined) return [...sections];
  return sections.filter((s) => allowed(s, role, packs) && shows(s.key, chosen));
}

/**
 * The sections a workspace may choose to show or hide: those it may have
 * (its packs), without the core three, in sidebar order.
 */
export function choosableSections(packs: readonly Pack[]): Section[] {
  return sections.filter((s) => !alwaysShown.has(s.key) && ("pack" in s ? packs.includes(s.pack) : true));
}

/** Whether the workspace's choice shows a section: always for the core three. */
export function shows(key: string, chosen: readonly ChosenSection[] | null): boolean {
  return chosen === null || alwaysShown.has(key) || (chosen as readonly string[]).includes(key);
}

/** Whether a section is shown: its permission, then its pack. */
export function allowed(section: { key: string; needs?: Permission; pack?: Pack }, role: Role | null, packs: readonly Pack[]): boolean {
  if (section.needs !== undefined && (role === null || !can(role, section.needs))) return false;
  return section.pack === undefined || packs.includes(section.pack);
}
