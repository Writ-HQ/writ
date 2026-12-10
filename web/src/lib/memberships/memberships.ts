import type { components } from "../api/schema.gen";
import { parseDollars } from "../payments/payments";
import { isId } from "../workspace/workspace";

// Memberships (decision 0062): types with a term and an optional price,
// and people's memberships of them, each with its terms. Status is worked
// out by the API on the workspace's clock. Pure, so tests can check it.

type S = components["schemas"];
export type MembershipType = S["MembershipType"];
export type Membership = S["Membership"];
export type MembershipTerm = S["MembershipTerm"];
export type MembershipStatus = S["MembershipStatus"];
export type PaidBy = S["MembershipPaidBy"];

/** The statuses, in the order the list's filter shows them. */
export const statuses: readonly MembershipStatus[] = ["active", "ending", "lapsed", "pending", "cancelled"];

/** The terms a type may have, in months; null is for life. */
export const termMonths: readonly (number | null)[] = [1, 3, 6, 12, 24, null];

/** How a term is recorded by hand; `later` also makes a pending membership. */
export const byHand = ["cash", "cheque", "etransfer", "other", "free"] as const;
export type ByHand = (typeof byHand)[number];

export const NAME_MAX = 100;
export const NOTE_MAX = 500;
/** A term's amount, in cents (RenewMembershipRequest). */
export const AMOUNT_MIN = 1;
export const AMOUNT_MAX = 10_000_000;
/** A type's price, in cents (CreateMembershipTypeRequest). */
export const PRICE_MIN = 100;
export const PRICE_MAX = 10_000_000;
/** How far ahead a first term may start, in days, as the API allows. */
export const DAYS_AHEAD = 30;
/** The most types a workspace has (decision 0062). */
export const TYPES_MAX = 50;

/** A type's name in the reader's language, or the other one. */
export function typeName(t: { name_en: string | null; name_fr: string | null }, locale: string): string {
  const [own, other] = locale === "fr" ? [t.name_fr, t.name_en] : [t.name_en, t.name_fr];
  return own ?? other ?? "";
}

/** Whether a status is one the list filter knows. */
export function isStatus(s: string): s is MembershipStatus {
  return (statuses as readonly string[]).includes(s);
}

/** The list's filters, from the URL: a status and a type, each optional. */
export type MembershipFilters = { status: MembershipStatus | null; type: string | null };

export function filtersFrom(query: Record<string, string | string[] | undefined>): MembershipFilters {
  const status = typeof query.status === "string" && isStatus(query.status) ? query.status : null;
  const type = typeof query.type === "string" && isId(query.type) ? query.type : null;
  return { status, type };
}

/**
 * A calendar day (YYYY-MM-DD) in the reader's words, never moved by a
 * time zone. format is next-intl's formatter, on the server or not.
 */
export function dayText(format: { dateTime: (d: Date, o: { dateStyle: "medium"; timeZone: "UTC" }) => string }, day: string): string {
  return format.dateTime(new Date(`${day}T12:00:00Z`), { dateStyle: "medium", timeZone: "UTC" });
}

/** The filters as the list page's query, on its first page. */
export function listParams(f: MembershipFilters): URLSearchParams {
  const q = new URLSearchParams();
  if (f.status) q.set("status", f.status);
  if (f.type) q.set("type", f.type);
  return q;
}

/** The list's path with filters changed, back on its first page. */
export function listHref(f: MembershipFilters, change: Partial<MembershipFilters> = {}): string {
  const s = listParams({ ...f, ...change }).toString();
  return s ? `/app/memberships?${s}` : "/app/memberships";
}

export type AmountProblem = "amount" | "amountRange";

/**
 * An amount as typed, in cents: null for nothing typed (no amount), or a
 * problem. A free term takes no amount.
 */
export function amountOf(typed: string): { ok: true; cents: number | null } | { ok: false; problem: AmountProblem } {
  if (!typed.trim()) return { ok: true, cents: null };
  const cents = parseDollars(typed);
  if (cents === null) return { ok: false, problem: "amount" };
  if (cents < AMOUNT_MIN || cents > AMOUNT_MAX) return { ok: false, problem: "amountRange" };
  return { ok: true, cents };
}

export type TypeProblem = "name" | "price" | "priceRange";

/** Checks a type's form before it goes to the API, which checks again. */
export function checkType(input: { nameEn: string; nameFr: string; term: string; price: string }):
  | { ok: true; body: { name_en: string | null; name_fr: string | null; term_months: number | null; price_cents: number | null } }
  | { ok: false; problems: Partial<Record<"name" | "price", TypeProblem>> } {
  const problems: Partial<Record<"name" | "price", TypeProblem>> = {};
  const nameEn = input.nameEn.trim();
  const nameFr = input.nameFr.trim();
  if ((!nameEn && !nameFr) || nameEn.length > NAME_MAX || nameFr.length > NAME_MAX) problems.name = "name";
  let price: number | null = null;
  if (input.price.trim()) {
    price = parseDollars(input.price);
    if (price === null) problems.price = "price";
    else if (price < PRICE_MIN || price > PRICE_MAX) problems.price = "priceRange";
  }
  if (Object.keys(problems).length) return { ok: false, problems };
  const term = input.term === "life" ? null : Number(input.term);
  return { ok: true, body: { name_en: nameEn || null, name_fr: nameFr || null, term_months: term, price_cents: price } };
}

/** A term as the type form's select names it. */
export function termValue(months: number | null): string {
  return months === null ? "life" : String(months);
}

/**
 * Whether a payment link can be asked for: a price, and not a membership
 * for life that already has its term.
 */
export function canAskPayment(m: Pick<Membership, "joined_on">, t: Pick<MembershipType, "price_cents" | "term_months">): boolean {
  if (t.price_cents === null) return false;
  return !(t.term_months === null && m.joined_on !== null);
}

/** Whether a renewal can be recorded: anything but a membership for life with its term. */
export function canRenew(m: Pick<Membership, "joined_on" | "ends_on">): boolean {
  return !(m.joined_on !== null && m.ends_on === null);
}
