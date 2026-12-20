import type { components } from "@/lib/api/schema.gen";

// The compliance check's result (decision 0095), read from a suggestion's
// body. The body is the assistant's, so it is checked here rather than
// trusted.

export type ComplianceFinding = components["schemas"]["ComplianceFinding"];
export type ComplianceBody = components["schemas"]["ComplianceCheckBody"];
type Suggestion = components["schemas"]["Suggestion"];

const checks = ["one_language", "picture_alt", "opt_in", "language_match", "partisan", "plain_language"] as const;
const outcomes = ["checked", "over_allowance", "failed"] as const;

/** Writ's own rules, which the app words; the model explains the rest. */
export type RuleCheck = "one_language" | "picture_alt" | "opt_in";
export function isRuleCheck(check: ComplianceFinding["check"]): check is RuleCheck {
  return check === "one_language" || check === "picture_alt" || check === "opt_in";
}

/** The body of a compliance check, or null for one this app cannot read. */
export function readCheck(s: Suggestion): ComplianceBody | null {
  const b = s.body as Partial<ComplianceBody>;
  if (!outcomes.includes(b.outcome as never) || typeof b.mailing_updated_at !== "string" || !Array.isArray(b.findings)) return null;
  const findings = b.findings.filter(
    (f): f is ComplianceFinding =>
      typeof f === "object" &&
      f !== null &&
      checks.includes(f.check as never) &&
      (f.severity === "warning" || f.severity === "note") &&
      typeof f.excerpt === "string" &&
      typeof f.explanation === "string",
  );
  return {
    outcome: b.outcome as ComplianceBody["outcome"],
    mailing_updated_at: b.mailing_updated_at,
    language: b.language === "fr" ? "fr" : "en",
    summary: typeof b.summary === "string" ? b.summary : "",
    findings,
  };
}

/** Whether the draft changed after it was read. */
export function isOutdated(body: ComplianceBody, mailingUpdatedAt: string): boolean {
  return new Date(mailingUpdatedAt).getTime() > new Date(body.mailing_updated_at).getTime();
}

/** Whether a check asked for at `askedAt` has arrived: the newest is at least as new. */
export function arrived(latest: Suggestion | null, askedAt: string | null): boolean {
  if (!askedAt) return true;
  return latest !== null && new Date(latest.created_at).getTime() >= new Date(askedAt).getTime();
}
