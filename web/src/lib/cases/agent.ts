import type { components } from "@/lib/api/schema.gen";

// The case agent's proposed step (decision 0098), read from a
// suggestion's body. The body is the assistant's, so it is checked here
// rather than trusted.

export type CaseStep = components["schemas"]["CaseStepBody"];
type Suggestion = components["schemas"]["Suggestion"];

export const steps = ["update_person", "ask_document", "agency_enquiry", "agency_reminder", "record_reply", "close_case"] as const;
export const emailSteps: readonly CaseStep["step"][] = ["update_person", "ask_document", "agency_enquiry", "agency_reminder"];

const str = (v: unknown): string => (typeof v === "string" ? v : "");
const obj = (v: unknown): Record<string, unknown> | null => (typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : null);

/** The step a case agent suggestion proposes, or null for one this app cannot read. */
export function readStep(s: Suggestion): CaseStep | null {
  const b = s.body;
  if (b.outcome !== "proposed" || !steps.includes(b.step as never)) return null;
  const out: CaseStep = { outcome: "proposed", step: b.step as CaseStep["step"], reason: str(b.reason), case_number: Number(b.case_number) || 0 };
  if (emailSteps.includes(out.step)) {
    const e = obj(b.email);
    if (!e || (e.language !== "en" && e.language !== "fr") || !str(e.subject) || !str(e.text)) return null;
    out.email = { to: str(e.to), language: e.language, subject: str(e.subject), text: str(e.text) };
    if (typeof e.agency_id === "string") {
      out.email.agency_id = e.agency_id;
      out.email.agency = str(e.agency);
    }
    return out;
  }
  out.note = str(b.note);
  if (!out.note) return null;
  if (b.status === "open" || b.status === "waiting") out.status = b.status;
  if (typeof b.due_on === "string" && /^\d{4}-\d{2}-\d{2}$/.test(b.due_on)) out.due_on = b.due_on;
  return out;
}
