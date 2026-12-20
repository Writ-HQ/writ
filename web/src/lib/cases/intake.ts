import type { components } from "@/lib/api/schema.gen";

// The intake assistant's proposal (decision 0096), read from a
// suggestion's body. The body is the assistant's, so it is checked here
// rather than trusted.

export type IntakeBody = components["schemas"]["IntakeBody"];
type Suggestion = components["schemas"]["Suggestion"];

const outcomes = ["proposed", "over_allowance", "failed"] as const;

const str = (v: unknown): string => (typeof v === "string" ? v : "");
const obj = (v: unknown): Record<string, unknown> | null => (typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Record<string, unknown>) : null);

/** The body of an intake suggestion, or null for one this app cannot read. */
export function readIntake(s: Suggestion): IntakeBody | null {
  const b = s.body;
  if (!outcomes.includes(b.outcome as never)) return null;
  const out: IntakeBody = { outcome: b.outcome as IntakeBody["outcome"] };
  if (out.outcome !== "proposed") return out;
  out.casework = b.casework === true;
  out.reason = str(b.reason);
  const reply = obj(b.reply);
  if (reply && (reply.language === "en" || reply.language === "fr") && str(reply.text)) {
    out.reply = { language: reply.language, text: str(reply.text) };
  }
  if (!out.casework) return out;

  const person = obj(b.person);
  const kase = obj(b.case);
  if (!person || !kase) return null;
  const np = obj(person.new);
  if (typeof person.id === "string") {
    out.person = { id: person.id, name: str(person.name) };
  } else if (np) {
    const language = np.language === "en" || np.language === "fr" ? np.language : "";
    out.person = {
      new: { first_name: str(np.first_name), last_name: str(np.last_name), email: str(np.email), phone: str(np.phone), language },
    };
  } else {
    return null;
  }
  const nc = obj(kase.new);
  if (typeof kase.id === "string" && typeof kase.number === "number") {
    out.case = { id: kase.id, number: kase.number, summary: str(kase.summary) };
  } else if (nc) {
    out.case = {
      new: {
        summary: str(nc.summary),
        topic_id: typeof nc.topic_id === "string" ? nc.topic_id : null,
        topic: str(nc.topic),
        agency: str(nc.agency),
        due_on: typeof nc.due_on === "string" ? nc.due_on : null,
      },
    };
  } else {
    return null;
  }
  return out;
}

/** Whether approving the proposal does something. */
export function canApprove(body: IntakeBody | null): boolean {
  return body?.outcome === "proposed" && body.casework === true && !!body.person && !!body.case;
}

/** The person's name as the proposal gives it. */
export function personName(body: IntakeBody): string {
  const p = body.person;
  if (!p) return "";
  if (p.name) return p.name;
  const n = p.new;
  return n ? [n.first_name, n.last_name].filter(Boolean).join(" ") || n.email || n.phone : "";
}
