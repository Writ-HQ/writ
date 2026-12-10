// The workspace's Today (GET /v1/tenants/{tenant_id}/today, decision
// 0016): tasks come as kinds and counts, which the overview words and
// links to the cases, team tasks (decision 0055) or memberships (decision
// 0062) they mean.

export const taskKinds = [
  "my_cases_overdue",
  "my_tasks_overdue",
  "my_tasks_due_today",
  "my_cases_quiet",
  "unassigned_cases",
  "memberships_lapsed",
  "memberships_ending",
] as const;
export type TaskKind = (typeof taskKinds)[number];
export type Task = { kind: TaskKind; count: number };

export type PeriodCount = { this_period: number; last_period: number };
export type CaseFigures = { period_days: number; opened: PeriodCount; closed: PeriodCount };

const isKind = (k: string): k is TaskKind => (taskKinds as readonly string[]).includes(k);

/** The tasks this app knows how to word, in the API's order; others are skipped, as the API asks. */
export function knownTasks(tasks: readonly { kind: string; count: number }[]): Task[] {
  return tasks.filter((t): t is Task => isKind(t.kind) && t.count > 0);
}

/** Where a task leads: the cases, tasks or memberships list, filtered to what it counts. */
export function taskHref(kind: TaskKind): string {
  switch (kind) {
    case "my_tasks_overdue":
      return "/app/tasks?due=overdue";
    case "my_tasks_due_today":
      return "/app/tasks?due=today";
    case "my_cases_overdue":
    case "my_cases_quiet":
      return "/app/casework?assignee=me&attention=1";
    case "unassigned_cases":
      return "/app/casework?assignee=none";
    case "memberships_lapsed":
      return "/app/memberships?status=lapsed";
    case "memberships_ending":
      return "/app/memberships?status=ending";
  }
}

/** The change from the period before as a fraction, or null when there was nothing before to compare with. */
export function change(p: PeriodCount): number | null {
  return p.last_period > 0 ? (p.this_period - p.last_period) / p.last_period : null;
}

// ---- The getting-started checklist (decision 0053) ----

export const checklistItems = ["add_people", "invite_team", "connect_social", "open_signup_form", "send_mailing"] as const;
export type ChecklistItem = (typeof checklistItems)[number];
export type ChecklistStep = { item: ChecklistItem; done: boolean };

const isItem = (i: string): i is ChecklistItem => (checklistItems as readonly string[]).includes(i);

/**
 * The checklist's items this app knows how to word, in the API's order;
 * others are skipped, as the API asks. Null when there is no checklist, or
 * nothing left on it that this app knows.
 */
export function knownChecklist(steps: readonly { item: string; done: boolean }[] | null | undefined): ChecklistStep[] | null {
  const known = (steps ?? []).filter((s): s is ChecklistStep => isItem(s.item));
  return known.some((s) => !s.done) ? known : null;
}

/** Where an item is done. */
export function checklistHref(item: ChecklistItem): string {
  switch (item) {
    case "add_people":
      return "/app/contacts/import";
    case "invite_team":
      return "/app/settings#team";
    case "connect_social":
      return "/app/inbox/accounts";
    case "open_signup_form":
      return "/app/forms/new";
    case "send_mailing":
      return "/app/email/new";
  }
}

// ---- Social, beside Today on the overview ----

/** Unread open conversations and comment threads (GET .../inbox-summary). */
export type InboxFigures = { unread: number; messages: number; comments: number };

/** A post due to go out, as the overview lists it. */
export type UpcomingPost = { id: string; text: string; at: string | null; account: string; platform: "facebook" | "instagram" };

/** How many scheduled posts the overview shows. */
export const UPCOMING_POSTS = 3;

/**
 * The next scheduled posts, soonest first, each with its account's name:
 * those to go out as soon as approved (no time) come first, as the API
 * orders them. A post whose account is unknown is named by its platform
 * alone (empty account).
 */
export function upcomingPosts(
  posts: readonly { id: string; text: string; scheduled_for: string | null; account_id: string; platform: "facebook" | "instagram"; status: string }[],
  accounts: readonly { id: string; name: string }[],
): UpcomingPost[] {
  const names = new Map(accounts.map((a) => [a.id, a.name]));
  return posts
    .filter((p) => p.status === "scheduled")
    .slice(0, UPCOMING_POSTS)
    .map((p) => ({ id: p.id, text: p.text, at: p.scheduled_for, account: names.get(p.account_id) ?? "", platform: p.platform }));
}
