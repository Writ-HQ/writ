import type { components } from "../api/schema.gen";
import { can, type Permission, type Role } from "../workspace/roles";
import type { Pack } from "../workspace/workspace";

// Activities on a person's record and their timeline (decision 0054). Pure,
// so tests can check them.

type S = components["schemas"];
export type Activity = S["Activity"];
export type ActivityKind = S["ActivityKind"];
export type TimelineItem = S["TimelineItem"];
export type TimelineSource = S["TimelineSource"];
export type TimelinePage = S["TimelinePage"];

export const SUMMARY_MAX = 200;
export const DETAILS_MAX = 10_000;
export const activityKinds: readonly ActivityKind[] = ["call", "meeting", "visit", "email", "letter", "note", "other"];
export const timelineSources: readonly TimelineSource[] = ["activities", "cases", "mailings", "consent", "conversations", "memberships", "petitions", "events"];

/** What a role needs, besides seeing people, to see each kind; as the API decides (a test pins it to timeline.go). */
export const sourceNeeds: Record<TimelineSource, Permission> = {
  activities: "person.read",
  cases: "case.read",
  mailings: "mailing.write",
  consent: "person.read",
  conversations: "inbox.read",
  memberships: "membership.read",
  petitions: "petition.read",
  events: "event.read",
};

/** The pack a workspace needs for a kind, for those in one. */
export const sourcePacks: Partial<Record<TimelineSource, Pack>> = { memberships: "nonprofit", petitions: "petitions" };

/** The kinds a role sees on a timeline in a workspace with these packs, for the filter. */
export function visibleSources(role: Role, workspacePacks: readonly Pack[]): TimelineSource[] {
  return timelineSources.filter((s) => can(role, sourceNeeds[s]) && (sourcePacks[s] === undefined || workspacePacks.includes(sourcePacks[s])));
}

/** Where an item opens in the app, if anywhere. */
export function itemHref(item: TimelineItem): string | null {
  if (item.case) return `/app/casework/${item.case.id}`;
  if (item.mailing) return `/app/email/${item.mailing.id}`;
  if (item.conversation) return `/app/inbox/${item.conversation.id}`;
  if (item.membership) return `/app/memberships/${item.membership.id}`;
  if (item.petition) return `/app/petitions/${item.petition.id}`;
  if (item.event) return `/app/events/${item.event.id}`;
  return null;
}

/** What the mail provider reported about a mailing someone was sent, worst first. */
export function mailingOutcome(m: NonNullable<TimelineItem["mailing"]>): "complained" | "bounced" | "unsubscribed" | "clicked" | "delivered" | "sent" {
  if (m.complained) return "complained";
  if (m.bounced) return "bounced";
  if (m.unsubscribed) return "unsubscribed";
  if (m.clicked) return "clicked";
  if (m.delivered) return "delivered";
  return "sent";
}

/** Items grouped by their day on the workspace's clock, keeping their order. */
export function byDay(items: readonly TimelineItem[], timeZone: string): { day: string; items: TimelineItem[] }[] {
  const fmt = new Intl.DateTimeFormat("en-CA", { timeZone, year: "numeric", month: "2-digit", day: "2-digit" });
  const out: { day: string; items: TimelineItem[] }[] = [];
  for (const item of items) {
    const day = fmt.format(new Date(item.at));
    const last = out.at(-1);
    if (last && last.day === day) last.items.push(item);
    else out.push({ day, items: [item] });
  }
  return out;
}

/** The query for one page: only some kinds, or all when every visible one is chosen. */
export function timelineQuery(show: readonly TimelineSource[], visible: readonly TimelineSource[], cursor: string | null) {
  const query: { show?: TimelineSource[]; cursor?: string; limit: number } = { limit: 25 };
  if (show.length > 0 && show.length < visible.length) query.show = [...show];
  if (cursor) query.cursor = cursor;
  return query;
}
