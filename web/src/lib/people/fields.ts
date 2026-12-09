import type { CustomFieldKind } from "./people";

// Defining a workspace's custom fields (decision 0014): the limits the API
// sets, checked here first so a form can point at the field to fix rather
// than send what would be refused. The API checks them all again.

export const fieldKinds: readonly CustomFieldKind[] = ["text", "number", "date", "yes_no", "choice"];

/** A workspace has at most this many fields. */
export const MAX_FIELDS = 50;
export const MAX_LABEL = 60;
export const MAX_OPTIONS = 50;
export const MAX_OPTION = 60;
/** Tag names (TagRequest) and case topic names (CaseTopicRequest). */
export const MAX_TAG = 50;
export const MAX_TOPIC = 60;

export const isFieldKind = (k: unknown): k is CustomFieldKind => typeof k === "string" && (fieldKinds as readonly string[]).includes(k);

/** A choice field's options as typed: one per line, trimmed, blank lines dropped. */
export function optionsFromText(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((o) => o.trim())
    .filter((o) => o !== "");
}

export const optionsToText = (options: readonly string[]) => options.join("\n");

/** Why a field's details cannot be sent, by form field; empty when they can. */
export type FieldProblems = {
  label?: "required" | "too_long";
  options?: "required" | "too_many" | "too_long" | "repeated";
};

export function checkLabel(label: string): FieldProblems["label"] {
  const l = label.trim();
  if (l === "") return "required";
  if (l.length > MAX_LABEL) return "too_long";
  return undefined;
}

/** The options of a choice field: 1 to 50, each 1 to 60 characters, each different. */
export function checkOptions(options: readonly string[]): FieldProblems["options"] {
  if (options.length === 0) return "required";
  if (options.length > MAX_OPTIONS) return "too_many";
  if (options.some((o) => o.length > MAX_OPTION)) return "too_long";
  if (new Set(options).size !== options.length) return "repeated";
  return undefined;
}

export function checkField(values: { label: string; kind: CustomFieldKind; options: readonly string[] }): FieldProblems {
  const problems: FieldProblems = {};
  const label = checkLabel(values.label);
  if (label) problems.label = label;
  if (values.kind === "choice") {
    const options = checkOptions(values.options);
    if (options) problems.options = options;
  }
  return problems;
}

/** A tag or topic name: trimmed, and within its limit. Null when it cannot be sent. */
export function cleanName(name: string, max: number): string | null {
  const n = name.trim();
  return n === "" || n.length > max ? null : n;
}
