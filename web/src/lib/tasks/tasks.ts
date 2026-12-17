import type { components } from "../api/schema.gen";
import { LIST_PAGE } from "../paging";

// The team's tasks (decision 0055): to-dos about a person or not, with
// whom they are for and the day they are due on the workspace's clock.
// Pure, so tests can check them.

type S = components["schemas"];
export type Task = S["Task"];

export const TITLE_MAX = 200;
export const NOTES_MAX = 5000;

/** The lists the Tasks page shows; the caller's open tasks by default. */
export const views = ["mine", "all", "unassigned", "done"] as const;
export type View = (typeof views)[number];
export const dues = ["overdue", "today"] as const;
export type Due = (typeof dues)[number];

export type TaskFilters = { view: View; due: Due | null; cursor: string | null };

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

/** The filters in a URL's query; anything unknown is left out. Done tasks are never filtered by when they were due. */
export function filtersFrom(params: Record<string, string | string[] | undefined>): TaskFilters {
  const view = one(params.view);
  const due = one(params.due);
  const after = one(params.after);
  const v: View = (views as readonly string[]).includes(view ?? "") ? (view as View) : "mine";
  return {
    view: v,
    due: v !== "done" && (dues as readonly string[]).includes(due ?? "") ? (due as Due) : null,
    cursor: after && after.length <= 500 ? after : null,
  };
}

/** The API's query for the filters. */
export function listQuery(f: TaskFilters, limit = LIST_PAGE) {
  return {
    limit,
    ...(f.cursor ? { cursor: f.cursor } : {}),
    ...(f.view === "done" ? { status: "done" as const } : {}),
    ...(f.view === "mine" ? { mine: true } : {}),
    ...(f.view === "unassigned" ? { unassigned: true } : {}),
    ...(f.due ? { due: f.due } : {}),
  };
}

/** Where a task stands against `today` (YYYY-MM-DD on the workspace's clock). */
export function dueState(task: Pick<Task, "done" | "due_on">, today: string): "done" | "overdue" | "today" | "later" | "none" {
  if (task.done) return "done";
  if (!task.due_on) return "none";
  if (task.due_on < today) return "overdue";
  return task.due_on === today ? "today" : "later";
}

/** What the task form holds: every value as typed; "" for none. */
export type TaskFormValues = { title: string; notes: string; assignee_id: string; due_on: string; person_id: string };

export function formValues(task: Task | null, defaults: Partial<TaskFormValues> = {}): TaskFormValues {
  if (!task) return { title: "", notes: "", assignee_id: "", due_on: "", person_id: "", ...defaults };
  return { title: task.title, notes: task.notes, assignee_id: task.assignee?.id ?? "", due_on: task.due_on ?? "", person_id: task.person?.id ?? "" };
}

/** The body that adds a task: empty values are left out, so the API makes it the caller's. */
export function createBody(v: TaskFormValues) {
  return {
    title: v.title.trim(),
    ...(v.notes.trim() ? { notes: v.notes } : {}),
    ...(v.assignee_id ? { assignee_id: v.assignee_id } : {}),
    ...(v.due_on ? { due_on: v.due_on } : {}),
    ...(v.person_id ? { person_id: v.person_id } : {}),
  };
}

/** The body that changes `before` into the values: only what changed, and emptied values cleared. */
export function updateBody(before: Task, v: TaskFormValues) {
  const was = formValues(before);
  const body: { title?: string; notes?: string; assignee_id?: string; due_on?: string; person_id?: string; clear?: ("assignee_id" | "due_on" | "person_id")[] } = {};
  if (v.title.trim() !== was.title) body.title = v.title.trim();
  if (v.notes !== was.notes) body.notes = v.notes;
  const clear: ("assignee_id" | "due_on" | "person_id")[] = [];
  for (const key of ["assignee_id", "due_on", "person_id"] as const) {
    if (v[key] === was[key]) continue;
    if (v[key]) body[key] = v[key];
    else clear.push(key);
  }
  if (clear.length > 0) body.clear = clear;
  return body;
}

/** Whether a title is one the API takes: one line, not empty. */
export function titleOk(title: string): boolean {
  const t = title.trim();
  return t.length > 0 && [...t].length <= TITLE_MAX && !/[\u0000-\u001f\u007f]/.test(t);
}
