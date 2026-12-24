import type { components } from "@/lib/api/schema.gen";
import { factsToCheck } from "../cases/agent";
import { validSubject } from "../mailboxes/emails";

// Ask Writ (decision 0102): a member's questions about the workspace's
// people, cases and tasks, and the answers an assistant that only reads
// gives them.

export type AskConversation = components["schemas"]["AskConversation"];
export type AskMessage = components["schemas"]["AskMessage"];
export type AskPlan = components["schemas"]["AskPlan"];
export type AskPlanItem = components["schemas"]["AskPlanItem"];
export type AskRecord = components["schemas"]["AskRecord"];

export const QUESTION_MAX = 1000;

/** Example questions, by their key in the messages. */
export const examples = ["waiting", "unassigned", "language", "tasks", "plan"] as const;

export type Piece = { text: string } | { record: AskRecord };
export type Block = { kind: "text"; pieces: Piece[] } | { kind: "list"; items: Piece[][] };

const REF = /\[((?:person|case|task):\d+)\]/;
const ITEM = /^\s*(?:[-•*]|\d+[.)])\s+/;

function piecesOf(line: string, records: ReadonlyMap<string, AskRecord>): Piece[] {
  // split with a group: text at even places, refs at odd ones.
  return line.split(REF).flatMap((part, i): Piece[] => {
    if (i % 2 === 0) return part ? [{ text: part }] : [];
    const record = records.get(part);
    return [record ? { record } : { text: `[${part}]` }];
  });
}

/**
 * An answer's plain text as paragraphs and lists, with the records it
 * names in their places. Nothing in it is ever read as HTML.
 */
export function blocksOf(answer: string, records: readonly AskRecord[]): Block[] {
  const byRef = new Map(records.map((r) => [r.ref, r]));
  const out: Block[] = [];
  for (const line of answer.split("\n")) {
    if (!line.trim()) continue;
    const item = ITEM.exec(line);
    if (!item) {
      out.push({ kind: "text", pieces: piecesOf(line.trim(), byRef) });
      continue;
    }
    const pieces = piecesOf(line.slice(item[0].length).trim(), byRef);
    const last = out.at(-1);
    if (last?.kind === "list") last.items.push(pieces);
    else out.push({ kind: "list", items: [pieces] });
  }
  return out;
}

/** Where a record opens. Tasks have no page of their own. */
export function recordHref(r: AskRecord): string {
  if (r.kind === "person") return `/app/contacts/${r.id}`;
  return r.kind === "case" ? `/app/casework/${r.id}` : "/app/tasks";
}

/** A case's number, which is in its ref. */
export function caseNumber(r: AskRecord): string {
  return r.ref.slice(r.ref.indexOf(":") + 1);
}

/** Whether the last question is still being worked on. */
export function answering(c: AskConversation): boolean {
  return c.messages.at(-1)?.status === "pending";
}

// Plans (decision 0103).

/** The longest text of each kind of item, as the module that does it allows. */
export const PLAN_TEXT_MAX: Record<AskPlanItem["kind"], number> = { task: 200, case_note: 10000, list: 80, email: 10000 };

/** An item as its reader is changing it. An empty due_on is no due date. */
export type PlanDraft = { text: string; subject: string; assignee_id: string; due_on: string };

export function draftOf(it: AskPlanItem, me: string): PlanDraft {
  return { text: it.text, subject: it.subject ?? "", assignee_id: it.assignee_id ?? me, due_on: it.due_on ?? "" };
}

/** Whether an item can be approved as it is written. */
export function draftReady(it: AskPlanItem, d: PlanDraft): boolean {
  return d.text.trim() !== "" && (it.kind !== "email" || validSubject(d.subject));
}

/** What approving an item sends: only a task has someone to do it and a day, and only an email a subject. */
export function approvalOf(it: AskPlanItem, d: PlanDraft) {
  if (it.kind === "email") return { id: it.id, text: d.text, subject: d.subject };
  return it.kind === "task" ? { id: it.id, text: d.text, assignee_id: d.assignee_id, due_on: d.due_on || null } : { id: it.id, text: d.text };
}

/** The person or case an item is about. */
export function sourceHref(it: AskPlanItem): string | null {
  if (it.case_id && it.kind !== "email") return `/app/casework/${it.case_id}`;
  return it.person_id ? `/app/contacts/${it.person_id}` : null;
}

/** Where what an item made can be seen, once it is done. */
export function madeHref(it: AskPlanItem): string | null {
  if (!it.made_id) return null;
  if (it.kind === "email") return `/app/contacts/${it.person_id}`;
  if (it.kind === "list") return `/app/contacts/lists/${it.made_id}`;
  return it.kind === "case_note" ? `/app/casework/${it.case_id}` : "/app/tasks?view=all";
}

/** Emails to check before they go, those that give the same dates and amounts together. */
export function groupByFacts(emails: AskPlanItem[], textOf: (it: AskPlanItem) => string): { facts: string[]; items: AskPlanItem[] }[] {
  const groups = new Map<string, { facts: string[]; items: AskPlanItem[] }>();
  for (const it of emails) {
    const facts = factsToCheck(textOf(it));
    const key = facts.join("\n");
    const group = groups.get(key) ?? { facts, items: [] };
    group.items.push(it);
    groups.set(key, group);
  }
  return [...groups.values()];
}
