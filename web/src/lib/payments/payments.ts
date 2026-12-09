import type { components } from "../api/schema.gen";

// Payments through the workspace's own Stripe account (decision 0057).
// Writ never sees card details: people pay on Stripe's page, and Writ
// records what Stripe reports.

export type Payment = components["schemas"]["Payment"];
export type PaymentAccount = components["schemas"]["PaymentAccount"];
export type PaymentKind = components["schemas"]["PaymentKind"];
export type PaymentStatus = components["schemas"]["PaymentStatus"];

/** The smallest and largest amounts the API takes, in cents ($1 to $100,000). */
export const MIN_CENTS = 100;
export const MAX_CENTS = 10_000_000;
export const MAX_DESCRIPTION = 200;

/** An amount in cents, in Canadian dollars, worded for the reader. */
export function formatCents(cents: number, locale: string): string {
  return new Intl.NumberFormat(locale === "fr" ? "fr-CA" : "en-CA", { style: "currency", currency: "CAD" }).format(cents / 100);
}

/**
 * Dollars as typed ("25", "25.50", "25,50", "$1,000", "1 000,00 $") in
 * cents; null when it is not an amount. A comma followed by exactly two
 * digits at the end is a decimal comma; any other comma or space groups
 * thousands.
 */
export function parseDollars(typed: string): number | null {
  let s = typed.replace(/[\s  $]/g, "");
  if (/,\d{2}$/.test(s) && !s.includes(".")) s = s.replace(/,(\d{2})$/, ".$1");
  s = s.replace(/,/g, "");
  if (!/^\d+(\.\d{1,2})?$/.test(s)) return null;
  const [whole, part = ""] = s.split(".");
  const cents = Number(whole) * 100 + Number(part.padEnd(2, "0"));
  return Number.isSafeInteger(cents) ? cents : null;
}

export type RequestProblem = "amount" | "amountRange" | "description";

/** Checks the request form before it goes to the API, which checks again. */
export function checkRequest(input: { amount: string; description: string }): { ok: true; cents: number; description: string } | { ok: false; problems: Partial<Record<"amount" | "description", RequestProblem>> } {
  const problems: Partial<Record<"amount" | "description", RequestProblem>> = {};
  const cents = parseDollars(input.amount);
  if (cents === null) problems.amount = "amount";
  else if (cents < MIN_CENTS || cents > MAX_CENTS) problems.amount = "amountRange";
  const description = input.description.trim();
  if (!description || description.length > MAX_DESCRIPTION || /[\r\n]/.test(description)) problems.description = "description";
  if (cents === null || Object.keys(problems).length) return { ok: false, problems };
  return { ok: true, cents, description };
}
