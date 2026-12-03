import type { components } from "../api/schema.gen";

// People as the web app shows and edits them (decision 0012). Pure, so the
// list, the person page and the forms share it, and tests can check it.

type S = components["schemas"];
export type Person = S["Person"];
export type PersonLanguage = S["PersonLanguage"];
export type Phone = S["Phone"];
export type PhoneKind = S["PhoneKind"];
export type Address = S["Address"];
export type AddressInput = S["AddressInput"];
export type Tag = S["TagSummary"];
export type CustomField = S["CustomField"];
export type CustomFieldKind = S["CustomFieldKind"];
export type ConsentChannel = S["ConsentChannel"];
export type ConsentStatus = S["ConsentStatus"];
export type ConsentSource = S["ConsentSource"];
export type ConsentChange = S["ConsentChange"];
export type DuplicateReason = S["DuplicateReason"];
export type SavedList = { id: string; name: string };

export const languages: readonly PersonLanguage[] = ["en", "fr", "unknown"];
export const phoneKinds: readonly PhoneKind[] = ["mobile", "home", "work", "other"];
export const consentChannels: readonly ConsentChannel[] = ["email", "sms", "phone", "mail"];
export const consentStatuses: readonly ConsentStatus[] = ["opted_in", "opted_out", "not_asked"];
/** The sources a person on the team may record; the others are Writ's own. */
export const recordableSources: readonly ConsentSource[] = ["in_person", "phone_call", "email", "letter", "other"];

/** The API's limits (CreatePersonRequest). */
export const MAX_EMAILS = 5;
export const MAX_PHONES = 5;
export const MAX_NAME = 100;

/** "First Last", or null when the person has no name yet. */
export function fullName(p: { first_name: string; last_name: string }): string | null {
  const name = [p.first_name, p.last_name].map((s) => s.trim()).filter(Boolean).join(" ");
  return name || null;
}

/** Two letters for an avatar, or "?" for someone with no name. */
export function initialsOf(p: { first_name: string; last_name: string }): string {
  const letters = [p.first_name, p.last_name].map((s) => s.trim()[0] ?? "").join("");
  return letters ? letters.toUpperCase() : "?";
}

/** A North American number as 613-555-0142; others as stored (E.164). */
export function displayPhone(number: string): string {
  const m = /^\+1(\d{3})(\d{3})(\d{4})$/.exec(number);
  return m ? `${m[1]}-${m[2]}-${m[3]}` : number;
}

/** An address as lines: street, then city, region and postal code, then the country if not Canada. */
export function addressLines(a: Address): string[] {
  const place = [a.city, a.region].filter(Boolean).join(", ");
  return [
    a.line2 ? `${a.line1}, ${a.line2}` : a.line1,
    [place, a.postal_code].filter(Boolean).join("  "),
    ...(a.country && a.country !== "CA" ? [a.country] : []),
  ];
}

export function addressToInput(a: Address): AddressFormValues {
  return { line1: a.line1, line2: a.line2 ?? "", city: a.city, region: a.region ?? "", postal_code: a.postal_code ?? "", country: a.country || "CA" };
}

/** Canada's provinces and territories, the regions the API accepts there. */
export const provinces = ["AB", "BC", "MB", "NB", "NL", "NS", "NT", "NU", "ON", "PE", "QC", "SK", "YT"] as const;

// ---- The list ----

/** A row of the people list: only what it shows. */
export type PersonRow = { id: string; first_name: string; last_name: string; email: string | null; phone: string | null; city: string | null; tags: Tag[] };

export function toRow(p: Person): PersonRow {
  return {
    id: p.id,
    first_name: p.first_name,
    last_name: p.last_name,
    email: p.emails[0] ?? null,
    phone: p.phones[0]?.number ?? null,
    city: p.household?.address.city ?? null,
    tags: p.tags,
  };
}

// ---- Forms ----

export type AddressFormValues = { line1: string; line2: string; city: string; region: string; postal_code: string; country: string };
export const emptyAddress: AddressFormValues = { line1: "", line2: "", city: "", region: "", postal_code: "", country: "CA" };

/** True when nothing of an address was typed. */
export function addressIsEmpty(a: AddressFormValues): boolean {
  return !a.line1.trim() && !a.line2.trim() && !a.city.trim() && !a.postal_code.trim();
}

export function toAddressInput(a: AddressFormValues): AddressInput {
  const country = a.country.trim().toUpperCase() || "CA";
  return {
    line1: a.line1.trim(),
    ...(a.line2.trim() ? { line2: a.line2.trim() } : {}),
    city: a.city.trim(),
    ...(a.region.trim() ? { region: a.region.trim().toUpperCase() } : {}),
    ...(a.postal_code.trim() ? { postal_code: a.postal_code.trim().toUpperCase() } : {}),
    country,
  };
}

/** What the add and edit forms hold: every value as typed. */
export type PersonFormValues = {
  first_name: string;
  last_name: string;
  language: PersonLanguage;
  emails: { value: string }[];
  phones: { number: string; kind: PhoneKind }[];
  tag_ids: string[];
  /** Keyed by field id; "" for no value. yes_no fields hold "yes" or "no". */
  fields: Record<string, string>;
};

export function personToForm(p: Person, fields: readonly CustomField[]): PersonFormValues {
  return {
    first_name: p.first_name,
    last_name: p.last_name,
    language: p.language,
    emails: p.emails.map((value) => ({ value })),
    phones: p.phones.map((ph) => ({ number: displayPhone(ph.number), kind: ph.kind })),
    tag_ids: p.tags.map((t) => t.id),
    fields: Object.fromEntries(fields.map((f) => [f.id, fieldToText(f.kind, p.fields[f.id])])),
  };
}

export const emptyPerson: PersonFormValues = { first_name: "", last_name: "", language: "unknown", emails: [], phones: [], tag_ids: [], fields: {} };

/** A stored custom field value as the form shows it. */
export function fieldToText(kind: CustomFieldKind, value: unknown): string {
  if (value === null || value === undefined) return "";
  if (kind === "yes_no") return value === true ? "yes" : value === false ? "no" : "";
  return String(value);
}

/**
 * A typed custom field value as the API takes it: null clears it. Returns
 * undefined for a value that does not suit the field, for the form to flag.
 */
export function fieldFromText(field: Pick<CustomField, "kind" | "options">, text: string): string | number | boolean | null | undefined {
  const t = text.trim();
  if (!t) return null;
  switch (field.kind) {
    case "text":
      return t.length <= 1000 ? t : undefined;
    case "number": {
      const n = Number(t.replace(",", "."));
      return Number.isFinite(n) ? n : undefined;
    }
    case "date":
      return /^\d{4}-\d{2}-\d{2}$/.test(t) && !Number.isNaN(Date.parse(`${t}T00:00:00Z`)) ? t : undefined;
    case "yes_no":
      return t === "yes" ? true : t === "no" ? false : undefined;
    case "choice":
      return field.options.includes(t) ? t : undefined;
  }
}

/**
 * The form's values as the API's request body. Only fields that changed
 * from `before` go into an update; a create sends what was typed. Returns
 * the field ids whose values did not suit them instead, if any.
 */
export function personRequest(
  values: PersonFormValues,
  fields: readonly CustomField[],
  before?: PersonFormValues,
): { ok: true; body: PersonRequestBody } | { ok: false; badFields: string[] } {
  const badFields: string[] = [];
  const fieldValues: Record<string, unknown> = {};
  for (const f of fields) {
    const text = values.fields[f.id] ?? "";
    if (before && (before.fields[f.id] ?? "") === text) continue;
    const v = fieldFromText(f, text);
    if (v === undefined) badFields.push(f.id);
    else if (v !== null || before) fieldValues[f.id] = v;
  }
  if (badFields.length) return { ok: false, badFields };

  const emails = values.emails.map((e) => e.value.trim()).filter(Boolean);
  const phones = values.phones.filter((p) => p.number.trim()).map((p) => ({ number: p.number.trim(), kind: p.kind }));
  const body: PersonRequestBody = {};
  const changed = <K extends keyof PersonFormValues>(k: K, same: (a: PersonFormValues[K], b: PersonFormValues[K]) => boolean) =>
    !before || !same(values[k], before[k]);
  if (changed("first_name", (a, b) => a.trim() === b.trim())) body.first_name = values.first_name.trim();
  if (changed("last_name", (a, b) => a.trim() === b.trim())) body.last_name = values.last_name.trim();
  if (changed("language", (a, b) => a === b)) body.language = values.language;
  if (!before || JSON.stringify(emails) !== JSON.stringify(before.emails.map((e) => e.value.trim()).filter(Boolean))) body.emails = emails;
  if (!before || JSON.stringify(phones) !== JSON.stringify(before.phones.filter((p) => p.number.trim()).map((p) => ({ number: p.number.trim(), kind: p.kind }))))
    body.phones = phones;
  if (changed("tag_ids", (a, b) => [...a].sort().join() === [...b].sort().join())) body.tag_ids = values.tag_ids;
  if (Object.keys(fieldValues).length) body.fields = fieldValues;
  if (!before) {
    // A create leaves out what is empty.
    if (!body.first_name) delete body.first_name;
    if (!body.last_name) delete body.last_name;
    if (!emails.length) delete body.emails;
    if (!phones.length) delete body.phones;
    if (!values.tag_ids.length) delete body.tag_ids;
  }
  return { ok: true, body };
}

export type PersonRequestBody = {
  first_name?: string;
  last_name?: string;
  language?: PersonLanguage;
  emails?: string[];
  phones?: { number: string; kind?: PhoneKind }[];
  tag_ids?: string[];
  fields?: Record<string, unknown>;
};
