import type { components } from "../api/schema.gen";

// Matching an import's columns to what they hold (decision 0019), checked
// here as the API checks it, so the form can say what is wrong before it
// sends anything.

type S = components["schemas"];
export type Import = S["Import"];
export type ImportStatus = S["ImportStatus"];
export type ImportColumn = S["ImportColumn"];
export type ImportTarget = S["ImportTarget"];
export type ColumnMapping = S["ImportColumnMapping"];
export type ImportProblem = S["ImportProblem"];

/** The targets in the order the form offers them. */
export const targets: readonly ImportTarget[] = [
  "ignore",
  "first_name",
  "last_name",
  "email",
  "phone",
  "language",
  "line1",
  "line2",
  "city",
  "region",
  "postal_code",
  "country",
  "address",
  "tags",
  "field",
];

/** An address's parts, which a whole address in one cell rules out. */
const addressParts: ReadonlySet<ImportTarget> = new Set(["line1", "line2", "city", "region", "postal_code", "country"]);

/** Targets more than one column may hold. */
const repeatable: ReadonlySet<ImportTarget> = new Set(["email", "phone", "ignore"]);

/** One column's choice in the form: a target, or `field:<id>` for a custom field. */
export type Choice = string;

export function choiceOf(m: { target: ImportTarget; field_id?: string } | null | undefined): Choice {
  if (!m) return "ignore";
  return m.target === "field" && m.field_id ? `field:${m.field_id}` : m.target;
}

/**
 * The form's starting choices: the mapping already sent, if any, or else
 * what each header suggests (never a suggestion that would clash).
 */
export function initialChoices(columns: readonly ImportColumn[], mapping: readonly ColumnMapping[] | null): Choice[] {
  if (mapping) {
    const by = new Map(mapping.map((m) => [m.column, m]));
    return columns.map((c) => choiceOf(by.get(c.index)));
  }
  const taken = new Set<string>();
  return columns.map((c) => {
    const s = c.suggested;
    if (!s || s === "field") return "ignore";
    if (!repeatable.has(s) && taken.has(s)) return "ignore";
    taken.add(s);
    return s;
  });
}

export type MappingProblem = { kind: "nothing" } | { kind: "twice"; columns: number[] } | { kind: "addressBoth" };

/** The mapping the API takes, or why the choices cannot be sent. */
export function toMapping(columns: readonly ImportColumn[], choices: readonly Choice[]): { ok: true; mapping: ColumnMapping[] } | { ok: false; problems: MappingProblem[] } {
  const mapping: ColumnMapping[] = [];
  const seen = new Map<string, number[]>();
  columns.forEach((c, i) => {
    const choice = choices[i] ?? "ignore";
    if (choice === "ignore") return;
    if (choice.startsWith("field:")) mapping.push({ column: c.index, target: "field", field_id: choice.slice(6) });
    else mapping.push({ column: c.index, target: choice as ImportTarget });
    if (!repeatable.has(choice as ImportTarget)) seen.set(choice, [...(seen.get(choice) ?? []), c.index]);
  });
  const problems: MappingProblem[] = [];
  for (const cols of seen.values()) if (cols.length > 1) problems.push({ kind: "twice", columns: cols });
  if (seen.has("address") && mapping.some((m) => addressParts.has(m.target))) problems.push({ kind: "addressBoth" });
  if (!mapping.some((m) => m.target === "first_name" || m.target === "last_name" || m.target === "email" || m.target === "phone")) problems.unshift({ kind: "nothing" });
  return problems.length ? { ok: false, problems } : { ok: true, mapping };
}

/** The first line an office's export starts with (decision 0020); a campaign refuses such a file. */
export const OFFICE_MARKER = "# Writ office export";

/** True when a file's first bytes are an office export's marker, after any byte-order mark. */
export function isOfficeExport(start: string): boolean {
  return start.replace(/^﻿/, "").startsWith(OFFICE_MARKER);
}

/** The counts of a Mailchimp import's check (decision 0092), in the order the page shows them. */
export const mailchimpCounts = ["opted_in", "no_opt_in_time", "opted_out", "suppressed", "not_subscribed", "unknown_kind"] as const;

/** The kinds of people in a Mailchimp upload, in the order the page shows them. */
export const mailchimpKinds = ["subscribed", "unsubscribed", "cleaned", "non_subscribed", "unknown"] as const;

/** The API's limit on an upload: 5 MB. */
export const MAX_IMPORT_BYTES = 5 * 1024 * 1024;

/** Whether the page should look again soon: the import is being written. */
export function isWorking(status: ImportStatus): boolean {
  return status === "committing";
}
