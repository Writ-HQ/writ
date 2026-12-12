import type { components } from "../api/schema.gen";
import { consentChannels, consentStatuses, fieldFromText, fieldToText, languages, type ConsentChannel, type ConsentStatus, type CustomField, type PersonLanguage, type Tag } from "../people/people";

// Lists that update themselves (decision 0017): a name and a saved filter.
// Pure, so the form, the list pages and the tests share it. The form holds
// every choice as text; formToFilter turns it into the API's ListFilter and
// filterToForm turns a saved filter back into the form.

type S = components["schemas"];
export type ListFilter = S["ListFilter"];
export type List = S["List"];

/** The API's limits (ListFilter, CreateListRequest). */
export const MAX_NAME = 80;
export const MAX_FILTER_TAGS = 50;
export const MAX_FILTER_FIELDS = 10;
export const MAX_POSTAL_PREFIX = 6;
export const MAX_CITY = 100;

export type YesNoAny = "" | "yes" | "no";

/** What the list form holds. "" means "any". */
export type FilterFormValues = {
  tag_ids: string[];
  language: "" | PersonLanguage;
  consent_channel: "" | ConsentChannel;
  consent_status: ConsentStatus;
  city: string;
  postal_prefix: string;
  /** A riding's id (decision 0075), or "" for any. */
  district_id: string;
  /** Values as the person form shows them (see fieldToText). */
  fields: { field_id: string; value: string }[];
  has_email: YesNoAny;
  has_phone: YesNoAny;
};

export const emptyFilterForm: FilterFormValues = {
  tag_ids: [],
  language: "",
  consent_channel: "",
  consent_status: "opted_in",
  city: "",
  postal_prefix: "",
  district_id: "",
  fields: [],
  has_email: "",
  has_phone: "",
};

/** A postal prefix as the API keeps it: capitals, no spaces. */
export function cleanPostalPrefix(text: string): string {
  return text.replace(/\s+/g, "").toUpperCase();
}

const yesNo = (v: boolean | undefined): YesNoAny => (v === true ? "yes" : v === false ? "no" : "");

/**
 * A saved filter as the form shows it. Tags and fields deleted since the
 * list was made are left out (the form cannot offer them, and the API
 * refuses them); `dropped` counts them, so the form can say that saving
 * removes them. A deleted tag or field matches nobody.
 */
export function filterToForm(
  filter: ListFilter,
  tags: readonly Pick<Tag, "id">[],
  fields: readonly CustomField[],
): { values: FilterFormValues; dropped: { tags: number; fields: number } } {
  const liveTags = new Set(tags.map((t) => t.id));
  const byId = new Map(fields.map((f) => [f.id, f]));
  const tagIds = filter.tag_ids ?? [];
  const conditions = filter.fields ?? [];
  const keptTags = tagIds.filter((id) => liveTags.has(id));
  const keptFields = conditions.filter((c) => byId.has(c.field_id));
  return {
    values: {
      tag_ids: keptTags,
      language: filter.language ?? "",
      consent_channel: filter.consent?.channel ?? "",
      consent_status: filter.consent?.status ?? "opted_in",
      city: filter.city ?? "",
      postal_prefix: filter.postal_prefix ?? "",
      district_id: filter.district_id ?? "",
      fields: keptFields.map((c) => ({ field_id: c.field_id, value: fieldToText(byId.get(c.field_id)!.kind, c.value) })),
      has_email: yesNo(filter.has_email),
      has_phone: yesNo(filter.has_phone),
    },
    dropped: { tags: tagIds.length - keptTags.length, fields: conditions.length - keptFields.length },
  };
}

/** What is wrong with a part of the form, keyed by the form's path ("city", "fields.0.value"). */
export type FilterProblem = "required" | "invalid" | "tooLong" | "tooMany" | "repeated";

/**
 * The form's choices as the API's ListFilter, leaving out what is "any".
 * Returns the problems instead, if any part does not suit the API.
 */
export function formToFilter(
  values: FilterFormValues,
  fields: readonly CustomField[],
): { ok: true; filter: ListFilter } | { ok: false; problems: Record<string, FilterProblem> } {
  const problems: Record<string, FilterProblem> = {};
  const filter: ListFilter = {};

  const tagIds = [...new Set(Array.isArray(values.tag_ids) ? values.tag_ids : [])];
  if (tagIds.length > MAX_FILTER_TAGS) problems.tag_ids = "tooMany";
  else if (tagIds.length) filter.tag_ids = tagIds;

  if (values.language) {
    if ((languages as readonly string[]).includes(values.language)) filter.language = values.language;
    else problems.language = "invalid";
  }

  if (values.consent_channel) {
    if (!(consentChannels as readonly string[]).includes(values.consent_channel) || !(consentStatuses as readonly string[]).includes(values.consent_status))
      problems.consent_channel = "invalid";
    else filter.consent = { channel: values.consent_channel, status: values.consent_status };
  }

  const city = values.city.trim();
  if ([...city].length > MAX_CITY) problems.city = "tooLong";
  else if (city) filter.city = city;

  const prefix = cleanPostalPrefix(values.postal_prefix);
  if (prefix.length > MAX_POSTAL_PREFIX) problems.postal_prefix = "tooLong";
  else if (!/^[A-Z0-9]*$/.test(prefix)) problems.postal_prefix = "invalid";
  else if (prefix) filter.postal_prefix = prefix;

  if (values.district_id) {
    if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(values.district_id)) filter.district_id = values.district_id;
    else problems.district_id = "invalid";
  }

  const byId = new Map(fields.map((f) => [f.id, f]));
  const seen = new Set<string>();
  const conditions: NonNullable<ListFilter["fields"]> = [];
  values.fields.forEach((c, i) => {
    const field = byId.get(c.field_id);
    if (!field) {
      problems[`fields.${i}.field_id`] = "required";
      return;
    }
    if (seen.has(field.id)) {
      problems[`fields.${i}.field_id`] = "repeated";
      return;
    }
    seen.add(field.id);
    const value = fieldFromText(field, c.value);
    if (value === null) problems[`fields.${i}.value`] = "required";
    else if (value === undefined) problems[`fields.${i}.value`] = "invalid";
    else conditions.push({ field_id: field.id, value });
  });
  if (values.fields.length > MAX_FILTER_FIELDS) problems.fields = "tooMany";
  else if (conditions.length) filter.fields = conditions;

  if (values.has_email) filter.has_email = values.has_email === "yes";
  if (values.has_phone) filter.has_phone = values.has_phone === "yes";

  return Object.keys(problems).length ? { ok: false, problems } : { ok: true, filter };
}

/** Whether two filters say the same thing (tag order aside). */
export function sameFilter(a: ListFilter, b: ListFilter): boolean {
  const norm = (f: ListFilter) => {
    const g: Record<string, unknown> = { ...f, tag_ids: f.tag_ids?.length ? [...f.tag_ids].sort() : undefined };
    return JSON.stringify(Object.keys(g).sort().map((k) => [k, g[k]]));
  };
  return norm(a) === norm(b);
}

/**
 * Where the form shows a problem the API found, by the API's field name
 * ("filter.fields[2].value" is the form's "fields.2.value"), or null for
 * one the form has no place for.
 */
export function formPathOf(apiField: string): string | null {
  if (apiField === "name") return "name";
  const m = /^filter\.(tag_ids|language|city|postal_prefix|district_id|has_email|has_phone)(?:\[\d+\])?$/.exec(apiField);
  if (m) return m[1] ?? null;
  if (/^filter\.consent(\.|$)/.test(apiField)) return "consent_channel";
  const f = /^filter\.fields\[(\d+)\]\.(field_id|value)$/.exec(apiField);
  if (f) return `fields.${f[1]}.${f[2]}`;
  return null;
}

// ---- In plain words ----

/** A translator for the App.lists.describe namespace (next-intl's t, or createTranslator's). */
export type Words = (key: string, values?: Record<string, string | number>) => string;

/**
 * A filter as short phrases, one per part, such as "who prefer French",
 * "opted in to email", "in Lakeview" and "tagged Volunteer or Driver".
 * Tags and fields are named from the workspace's own; one deleted since
 * is said so. An empty filter gives no phrases (it matches everyone).
 */
export function describeFilter(
  filter: ListFilter,
  names: { tags: readonly Tag[]; fields: readonly CustomField[]; districts?: ReadonlyMap<string, string> },
  t: Words,
  locale: string,
): string[] {
  const out: string[] = [];
  const or = new Intl.ListFormat(locale, { type: "disjunction" });
  const tags = new Map(names.tags.map((x) => [x.id, x.name]));
  const fields = new Map(names.fields.map((f) => [f.id, f]));

  // Where first, so the sentence reads "People in Lakeview, who prefer French and …".
  if (filter.city) out.push(t("city", { city: filter.city }));
  if (filter.postal_prefix) out.push(t("postalPrefix", { prefix: filter.postal_prefix }));
  if (filter.district_id) {
    const riding = names.districts?.get(filter.district_id);
    out.push(riding ? t("riding", { riding }) : t("ridingUnnamed"));
  }
  if (filter.language) out.push(t(`language.${filter.language}`));
  if (filter.consent) out.push(t(`consent.${filter.consent.status}`, { channel: filter.consent.channel }));
  if (filter.tag_ids?.length) {
    const named = filter.tag_ids.map((id) => tags.get(id));
    const known = named.filter((n): n is string => !!n);
    // A deleted tag matches nobody, so it only matters when no tag is left.
    out.push(known.length ? t("tagged", { tags: or.format(known.map((name) => t("quoted", { name }))) }) : t("taggedGone"));
  }
  for (const c of filter.fields ?? []) {
    const field = fields.get(c.field_id);
    if (!field) {
      out.push(t("fieldGone"));
      continue;
    }
    const value = field.kind === "yes_no" ? t(c.value === true ? "yes" : "no") : String(c.value);
    out.push(t("field", { field: t("quoted", { name: field.label }), value }));
  }
  if (filter.has_email !== undefined) out.push(t(filter.has_email ? "hasEmail" : "noEmail"));
  if (filter.has_phone !== undefined) out.push(t(filter.has_phone ? "hasPhone" : "noPhone"));
  return out;
}

/** A filter as one sentence: "People who prefer French, in Lakeview and opted in to email." */
export function summarizeFilter(
  filter: ListFilter,
  names: { tags: readonly Tag[]; fields: readonly CustomField[]; districts?: ReadonlyMap<string, string> },
  t: Words,
  locale: string,
): string {
  const parts = describeFilter(filter, names, t, locale);
  if (!parts.length) return t("everyone");
  return t("summary", { parts: new Intl.ListFormat(locale, { type: "conjunction" }).format(parts) });
}

/** Assignees' names for showing, leaving out people no longer on the team. */
export function assigneeNames(list: Pick<List, "assignees">): string[] {
  return list.assignees.map((a) => a.display_name.trim()).filter(Boolean);
}
