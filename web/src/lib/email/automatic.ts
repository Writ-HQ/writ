import type { components } from "../api/schema.gen";

// Automatic messages (decision 0051): the switches, and turning the form
// on the settings page into what the API takes.

export type AutomaticMessage = components["schemas"]["AutomaticMessage"];
export type AutomaticKind = components["schemas"]["AutomaticKind"];
export type AutomaticInput = components["schemas"]["AutomaticMessageInput"];

/** The switches, in the order the page shows them. automatic.test.ts checks this is the API's list. */
export const automaticKinds = ["welcome", "birthday", "case_quiet", "membership_ending"] as const satisfies readonly AutomaticKind[];

export const AUTO_SUBJECT_MAX = 200;
export const AUTO_BODY_MAX = 20_000;

/** Whether the workspace writes the switch's message; the case reminder's words are Writ's. */
export function writesOwnText(kind: AutomaticKind): boolean {
  return kind !== "case_quiet";
}

export type AutomaticFormValues = {
  enabled: boolean;
  enSubject: string;
  enBody: string;
  frSubject: string;
  frBody: string;
  /** The birthday switch's date field, or "". */
  fieldId: string;
};

export function toFormValues(a: AutomaticMessage): AutomaticFormValues {
  return {
    enabled: a.enabled,
    enSubject: a.en?.subject ?? "",
    enBody: a.en?.body ?? "",
    frSubject: a.fr?.subject ?? "",
    frBody: a.fr?.body ?? "",
    fieldId: a.birthday_field_id ?? "",
  };
}

/** A form's problem, by field, for the page to word. */
export type AutomaticProblem = "subjectMissing" | "bodyMissing" | "noLanguage" | "noField";

/**
 * The request for a switch, or the form's problems. A language left wholly
 * empty is not written in; one half-written is a problem.
 */
export function toAutomaticInput(kind: AutomaticKind, v: AutomaticFormValues): { ok: true; input: AutomaticInput } | { ok: false; problems: Record<string, AutomaticProblem> } {
  if (!writesOwnText(kind)) return { ok: true, input: { enabled: v.enabled } };
  const problems: Record<string, AutomaticProblem> = {};
  const input: AutomaticInput = { enabled: v.enabled };
  for (const lang of ["en", "fr"] as const) {
    const subject = (lang === "en" ? v.enSubject : v.frSubject).trim();
    const body = (lang === "en" ? v.enBody : v.frBody).trim();
    if (!subject && !body) continue;
    if (!subject) problems[`${lang}Subject`] = "subjectMissing";
    if (!body) problems[`${lang}Body`] = "bodyMissing";
    if (subject && body) input[lang] = { subject, body };
  }
  if (v.enabled && !input.en && !input.fr && Object.keys(problems).length === 0) problems.enSubject = "noLanguage";
  if (kind === "birthday") {
    if (v.fieldId) input.birthday_field_id = v.fieldId;
    else if (v.enabled) problems.fieldId = "noField";
  }
  return Object.keys(problems).length ? { ok: false, problems } : { ok: true, input };
}
