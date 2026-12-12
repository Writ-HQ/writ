import type { components } from "@/lib/api/schema.gen";

// Breach records (decision 0070): the values a breach's fields take, what
// it still needs before it can close, Writ's suggestion on the risk, and
// which commissioner a province suggests. Every rule that decides anything
// is the API's; these only help the page say it.

export type Breach = components["schemas"]["Breach"];
export type BreachEvent = components["schemas"]["BreachEvent"];
export type Information = components["schemas"]["BreachInformation"];
export type Answer = components["schemas"]["BreachAnswer"];
export type Level = components["schemas"]["BreachLevel"];
export type Commissioner = components["schemas"]["BreachCommissioner"];
export type NotifiedHow = components["schemas"]["BreachNotifiedHow"];
export type Province = components["schemas"]["Province"];

export const TITLE_MAX = 200;
export const TEXT_MAX = 5000;
export const NOTES_MAX = 2000;
export const NAME_MAX = 200;
export const EMAIL_MAX = 254;
export const PEOPLE_MAX = 100_000_000;

export const informations: readonly Information[] = [
  "names",
  "contact_details",
  "addresses",
  "dates_of_birth",
  "case_notes",
  "health",
  "financial",
  "government_id",
  "donations",
  "other",
];
export const answers: readonly Answer[] = ["yes", "no", "unknown"];
export const levels: readonly Level[] = ["low", "medium", "high"];
export const commissioners: readonly Commissioner[] = ["federal", "quebec", "alberta", "british_columbia", "other", "none"];
export const notifiedHows: readonly NotifiedHow[] = ["email", "mail", "phone", "in_person", "public_notice"];

/** Kinds of information that are sensitive on their own. */
const sensitiveKinds: readonly Information[] = ["case_notes", "health", "financial", "government_id", "dates_of_birth"];

/** What a breach still needs before it can close, as the API decides it. */
export function missing(b: Pick<Breach, "real_risk" | "commissioner" | "commissioner_reported_on" | "people_notified_on">): string[] {
  if (b.real_risk === null) return ["real_risk"];
  if (!b.real_risk) return [];
  const out: string[] = [];
  if (b.commissioner === null) out.push("commissioner");
  else if (b.commissioner !== "none" && !b.commissioner_reported_on) out.push("commissioner_reported_on");
  if (!b.people_notified_on) out.push("people_notified_on");
  return out;
}

export type Suggestion = "likely" | "unlikely" | "unsure";

/**
 * Writ's suggestion on whether a breach creates a real risk of significant
 * harm, from the two factors the law names: how sensitive the information
 * is and how likely it is to be misused. It is a suggestion; the owner
 * decides. Information that was encrypted and is not lost, or recovered,
 * lowers the likelihood.
 */
export function suggestion(
  b: Pick<Breach, "sensitivity" | "misuse_likelihood" | "information" | "encrypted" | "recovered" | "malicious">,
): Suggestion {
  const sensitivity = b.sensitivity ?? (b.information.some((i) => sensitiveKinds.includes(i)) ? "high" : null);
  let likelihood = b.misuse_likelihood;
  if (!likelihood) {
    if (b.malicious === "yes") likelihood = "high";
    else if (b.encrypted === "yes" || b.recovered === "yes") likelihood = "low";
  }
  if (!sensitivity || !likelihood) return "unsure";
  if (sensitivity === "high" && likelihood !== "low") return "likely";
  if (likelihood === "high" && sensitivity !== "low") return "likely";
  if (sensitivity === "medium" && likelihood === "medium") return "likely";
  return "unlikely";
}

/** The commissioner the workspace's province suggests. */
export function suggestedCommissioner(province: Province | null | undefined): Commissioner {
  switch (province) {
    case "QC":
      return "quebec";
    case "AB":
      return "alberta";
    case "BC":
      return "british_columbia";
    default:
      return "federal";
  }
}

export type Step = "details" | "affected" | "assessment" | "notifying" | "close";

/** Whether each step of a breach has what it asks for. */
export function stepsDone(b: Breach): Record<Step, boolean> {
  return {
    details: b.circumstances.trim() !== "",
    affected: b.information.length > 0 && b.people_count !== null,
    assessment: b.real_risk !== null,
    notifying: b.real_risk === false || missing(b).length === 0,
    close: b.status === "closed",
  };
}

/** The day, or the period, a breach happened, as ISO days; null if unknown. */
export function period(b: Pick<Breach, "occurred_from" | "occurred_to">): { from: string | null; to: string | null } | null {
  if (!b.occurred_from && !b.occurred_to) return null;
  return { from: b.occurred_from, to: b.occurred_to };
}

/** The suggested file name of a printed report: no names, only the number and day. */
export function reportFileName(number: number, day: string): string {
  return `breach-${number}-${day}`;
}
