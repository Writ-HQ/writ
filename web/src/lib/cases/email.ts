import type { components } from "../api/schema.gen";

// Email forwarded to cases (decision 0037), as the web app shows it.
// Pure, so tests can check them; the API checks everything again.

type S = components["schemas"];
export type CaseEmail = S["CaseEmail"];
export type CaseEmailDetail = S["CaseEmailDetail"];

/**
 * What to put in a forwarded email's subject so Writ files it on a case:
 * the API reads "[Case #12]" and "[Dossier no 12]" alike.
 */
export function subjectTag(number: number, locale: string): string {
  return locale === "fr" ? `[Dossier no ${number}]` : `[Case #${number}]`;
}

/** A case number typed by hand ("12", "#12", " 12 "), or null. */
export function parseCaseNumber(input: string): number | null {
  const m = /^\s*#?\s*(\d{1,12})\s*$/.exec(input);
  if (!m) return null;
  const n = Number(m[1]);
  return Number.isSafeInteger(n) && n >= 1 ? n : null;
}

/** How many of an email's attachments became, or will become, documents. */
export function keptCount(e: Pick<CaseEmail, "attachments">): number {
  return e.attachments.filter((a) => a.kept).length;
}
