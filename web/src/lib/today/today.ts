// The workspace's Today (GET /v1/tenants/{tenant_id}/today, decision
// 0016): tasks come as kinds and counts, which the overview words and
// links to the cases they mean.

export const taskKinds = ["my_cases_overdue", "my_cases_quiet", "unassigned_cases"] as const;
export type TaskKind = (typeof taskKinds)[number];
export type Task = { kind: TaskKind; count: number };

export type PeriodCount = { this_period: number; last_period: number };
export type CaseFigures = { period_days: number; opened: PeriodCount; closed: PeriodCount };

const isKind = (k: string): k is TaskKind => (taskKinds as readonly string[]).includes(k);

/** The tasks this app knows how to word, in the API's order; others are skipped, as the API asks. */
export function knownTasks(tasks: readonly { kind: string; count: number }[]): Task[] {
  return tasks.filter((t): t is Task => isKind(t.kind) && t.count > 0);
}

/** Where a task leads: the cases list, filtered to the cases it counts. */
export function taskHref(kind: TaskKind): string {
  switch (kind) {
    case "my_cases_overdue":
    case "my_cases_quiet":
      return "/app/casework?assignee=me&attention=1";
    case "unassigned_cases":
      return "/app/casework?assignee=none";
  }
}

/** The change from the period before as a fraction, or null when there was nothing before to compare with. */
export function change(p: PeriodCount): number | null {
  return p.last_period > 0 ? (p.this_period - p.last_period) / p.last_period : null;
}
