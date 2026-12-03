import type { components } from "../api/schema.gen";
import type { SavedList } from "../people/people";

// The Volunteers screen's rules (decision 0017): a volunteer is a member
// with the volunteer role, and sees only the lists assigned to them.
// Assigning goes through PUT /lists/{id}/assignees, which replaces the
// whole set of members a list is assigned to, so a change to one
// volunteer is worked out from the list's full set as it is now.

type Member = components["schemas"]["Member"];
type List = components["schemas"]["List"];

export type Volunteer = Pick<Member, "id" | "user_id" | "display_name" | "email" | "created_at">;

/** A list as the screen shows it: its name and who it is assigned to, by user id. */
export type AssignableList = SavedList & { assigneeIds: string[] };

/** The API takes at most this many members per list. */
export const MAX_ASSIGNEES = 100;

/** The team's volunteers, in the order they joined (the API's order). */
export function volunteersOf(members: readonly Member[]): Volunteer[] {
  return members
    .filter((m) => m.role === "volunteer")
    .map(({ id, user_id, display_name, email, created_at }) => ({ id, user_id, display_name, email, created_at }));
}

export function toAssignable(list: Pick<List, "id" | "name" | "assignees">): AssignableList {
  return { id: list.id, name: list.name, assigneeIds: list.assignees.map((a) => a.id) };
}

/** The lists assigned to one user, in the lists' own order. */
export function listsFor(userId: string, lists: readonly AssignableList[]): AssignableList[] {
  return lists.filter((l) => l.assigneeIds.includes(userId));
}

/** The lists not yet assigned to one user, to offer them. */
export function listsNotFor(userId: string, lists: readonly AssignableList[]): AssignableList[] {
  return lists.filter((l) => !l.assigneeIds.includes(userId));
}

/**
 * The assignee set to send for a list after giving it to, or taking it
 * from, one member. Everyone else assigned stays assigned, in order. Ids
 * of people no longer on the team are dropped: the API refuses any id
 * that is not an active member, and such people cannot read the list
 * anyway. Repeats are dropped too (the API refuses them).
 */
export function nextAssignees(current: readonly string[], activeUserIds: Iterable<string>, userId: string, assign: boolean): string[] {
  const active = new Set(activeUserIds);
  const out: string[] = [];
  for (const id of current) if (id !== userId && active.has(id) && !out.includes(id)) out.push(id);
  if (assign) out.push(userId);
  return out;
}

/** Whether a list's assignees would change at all. */
export function sameMembers(a: readonly string[], b: readonly string[]): boolean {
  const x = new Set(a);
  const y = new Set(b);
  return x.size === y.size && [...x].every((id) => y.has(id));
}
