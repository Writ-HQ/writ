import type { components } from "../api/schema.gen";

// Payments through the workspace's own Helcim account (decisions 0057 and
// 0088). Writ never sees card details: people pay in Helcim's card form on
// Writ's pay page, and the API reads each payment back from Helcim before
// recording it.

export type Payment = components["schemas"]["Payment"];
export type PaymentAccount = components["schemas"]["PaymentAccount"];
export type PaymentKind = components["schemas"]["PaymentKind"];
export type PaymentStatus = components["schemas"]["PaymentStatus"];
export type PaymentLink = components["schemas"]["PaymentLink"];
export type PaymentCheckout = components["schemas"]["PaymentCheckout"];

/** The smallest and largest amounts the API takes, in cents ($1 to $100,000). */
export const MIN_CENTS = 100;
export const MAX_CENTS = 10_000_000;
export const MAX_DESCRIPTION = 200;
/** The longest Helcim API token the API takes. */
export const MAX_TOKEN = 500;
/** The longest payer name and email the API takes. */
export const MAX_PAYER_NAME = 300;
export const MAX_PAYER_EMAIL = 320;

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

/**
 * The token in a payment link's fragment (/pay#<token>), as the API
 * accepts it; null when there is none or it cannot be one.
 */
export function readPayToken(hash: string): string | null {
  const token = hash.startsWith("#") ? hash.slice(1) : hash;
  return /^[A-Za-z0-9_-]{20,128}$/.test(token) ? token : null;
}

export type PayerProblem = "name" | "email";

/**
 * Checks the payer's name (optional) and email (required) before the API
 * does: one address, as typed, with no display name.
 */
export function checkPayer(input: { name: string; email: string }): { ok: true; name: string; email: string } | { ok: false; problems: Partial<Record<PayerProblem, PayerProblem>> } {
  const problems: Partial<Record<PayerProblem, PayerProblem>> = {};
  const name = input.name.trim();
  const email = input.email.trim();
  if (name.length > MAX_PAYER_NAME || /[\r\n]/.test(name)) problems.name = "name";
  if (!email || email.length > MAX_PAYER_EMAIL || !/^[^\s@<>(),;:"]+@[^\s@<>(),;:"]+\.[^\s@<>(),;:"]+$/.test(email)) problems.email = "email";
  if (Object.keys(problems).length) return { ok: false, problems };
  return { ok: true, name, email };
}
