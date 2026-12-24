import type { components } from "@/lib/api/schema.gen";

// Ask Writ (decision 0102): a member's questions about the workspace's
// people, cases and tasks, and the answers an assistant that only reads
// gives them.

export type AskConversation = components["schemas"]["AskConversation"];
export type AskMessage = components["schemas"]["AskMessage"];
export type AskRecord = components["schemas"]["AskRecord"];

export const QUESTION_MAX = 1000;

/** Example questions, by their key in the messages. */
export const examples = ["waiting", "unassigned", "language", "tasks"] as const;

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
