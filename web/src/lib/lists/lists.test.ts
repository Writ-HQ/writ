import { readFileSync } from "node:fs";
import { join } from "node:path";
import { createTranslator } from "next-intl";
import { describe, expect, it } from "vitest";

import type { CustomField, Tag } from "../people/people";
import {
  cleanPostalPrefix,
  describeFilter,
  emptyFilterForm,
  filterToForm,
  formPathOf,
  formToFilter,
  sameFilter,
  summarizeFilter,
  type FilterFormValues,
  type ListFilter,
  type Words,
} from "./lists";

// Fictional ids and names only.
const TAG_VOL = "00000000-0000-4000-8000-000000000001";
const TAG_SIGN = "00000000-0000-4000-8000-000000000002";
const TAG_GONE = "00000000-0000-4000-8000-0000000000ff";
const F_WARD = "00000000-0000-4000-8000-000000000011";
const F_AGE = "00000000-0000-4000-8000-000000000012";
const F_MEMBER = "00000000-0000-4000-8000-000000000013";
const F_SINCE = "00000000-0000-4000-8000-000000000014";
const F_NOTE = "00000000-0000-4000-8000-000000000015";
const F_GONE = "00000000-0000-4000-8000-0000000000fe";

const field = (id: string, label: string, kind: CustomField["kind"], options: string[] = []): CustomField => ({ id, label, kind, options, created_at: "", updated_at: "" });
const fields = [
  field(F_WARD, "Ward", "choice", ["North", "South"]),
  field(F_AGE, "Age", "number"),
  field(F_MEMBER, "Member", "yes_no"),
  field(F_SINCE, "Since", "date"),
  field(F_NOTE, "Note", "text"),
];
const tags: Tag[] = [
  { id: TAG_VOL, name: "Volunteer" },
  { id: TAG_SIGN, name: "Lawn sign" },
];

function words(locale: "en" | "fr"): Words {
  const messages = JSON.parse(readFileSync(join(import.meta.dirname, "..", "..", "..", "messages", `${locale}.json`), "utf8"));
  const t = createTranslator({ locale, messages, namespace: "App.lists.describe" });
  return (key, values) => (t as unknown as Words)(key, values);
}

const full: ListFilter = {
  tag_ids: [TAG_VOL, TAG_SIGN],
  language: "fr",
  consent: { channel: "email", status: "opted_in" },
  city: "Lakeview",
  postal_prefix: "K1A",
  fields: [
    { field_id: F_WARD, value: "North" },
    { field_id: F_AGE, value: 42 },
    { field_id: F_MEMBER, value: false },
    { field_id: F_SINCE, value: "2026-01-15" },
    { field_id: F_NOTE, value: "Prefers mornings" },
  ],
  has_email: true,
  has_phone: false,
};

describe("formToFilter and filterToForm", () => {
  it("leave out everything that is “any”", () => {
    expect(formToFilter(emptyFilterForm, fields)).toEqual({ ok: true, filter: {} });
  });

  it("round-trip every part of a filter", () => {
    const { values, dropped } = filterToForm(full, tags, fields);
    expect(dropped).toEqual({ tags: 0, fields: 0 });
    expect(values.fields).toEqual([
      { field_id: F_WARD, value: "North" },
      { field_id: F_AGE, value: "42" },
      { field_id: F_MEMBER, value: "no" },
      { field_id: F_SINCE, value: "2026-01-15" },
      { field_id: F_NOTE, value: "Prefers mornings" },
    ]);
    expect(values.has_email).toBe("yes");
    expect(values.has_phone).toBe("no");
    expect(formToFilter(values, fields)).toEqual({ ok: true, filter: full });
  });

  it("round-trip the empty filter", () => {
    const { values } = filterToForm({}, tags, fields);
    expect(values).toEqual(emptyFilterForm);
    expect(formToFilter(values, fields)).toEqual({ ok: true, filter: {} });
  });

  it("clean what was typed as the API keeps it", () => {
    const values: FilterFormValues = { ...emptyFilterForm, city: "  Lakeview ", postal_prefix: "k1a 0b", tag_ids: [TAG_VOL, TAG_VOL], fields: [{ field_id: F_AGE, value: "3,5" }] };
    expect(formToFilter(values, fields)).toEqual({
      ok: true,
      filter: { city: "Lakeview", postal_prefix: "K1A0B", tag_ids: [TAG_VOL], fields: [{ field_id: F_AGE, value: 3.5 }] },
    });
    expect(cleanPostalPrefix(" h0h 0h0 ")).toBe("H0H0H0");
  });

  it("send consent only with a channel", () => {
    expect(formToFilter({ ...emptyFilterForm, consent_status: "opted_out" }, fields)).toEqual({ ok: true, filter: {} });
    expect(formToFilter({ ...emptyFilterForm, consent_channel: "sms", consent_status: "not_asked" }, fields)).toEqual({
      ok: true,
      filter: { consent: { channel: "sms", status: "not_asked" } },
    });
  });

  it("find what the API would refuse, by the form's path", () => {
    const values: FilterFormValues = {
      ...emptyFilterForm,
      postal_prefix: "K1A-0B",
      city: "x".repeat(101),
      fields: [
        { field_id: F_WARD, value: "East" },
        { field_id: F_AGE, value: "" },
        { field_id: F_WARD, value: "North" },
        { field_id: "", value: "" },
      ],
    };
    expect(formToFilter(values, fields)).toEqual({
      ok: false,
      problems: {
        postal_prefix: "invalid",
        city: "tooLong",
        "fields.0.value": "invalid",
        "fields.1.value": "required",
        "fields.2.field_id": "repeated",
        "fields.3.field_id": "required",
      },
    });
    expect(formToFilter({ ...emptyFilterForm, postal_prefix: "K1A0B0X" }, fields)).toMatchObject({ ok: false, problems: { postal_prefix: "tooLong" } });
  });

  it("leave out tags and fields deleted since, and count them", () => {
    const { values, dropped } = filterToForm({ tag_ids: [TAG_GONE, TAG_SIGN], fields: [{ field_id: F_GONE, value: "x" }] }, tags, fields);
    expect(values.tag_ids).toEqual([TAG_SIGN]);
    expect(values.fields).toEqual([]);
    expect(dropped).toEqual({ tags: 1, fields: 1 });
  });

  it("compare filters whatever the tags' order", () => {
    expect(sameFilter({ tag_ids: [TAG_VOL, TAG_SIGN], city: "A" }, { city: "A", tag_ids: [TAG_SIGN, TAG_VOL] })).toBe(true);
    expect(sameFilter({ city: "A" }, { city: "B" })).toBe(false);
  });
});

describe("the riding (decision 0075)", () => {
  const RIDING = "01a26a68-caa2-73e4-86eb-034633a5055f";

  it("round-trips through the form", () => {
    const { values } = filterToForm({ district_id: RIDING }, tags, fields);
    expect(values.district_id).toBe(RIDING);
    expect(formToFilter(values, fields)).toEqual({ ok: true, filter: { district_id: RIDING } });
    expect(formToFilter({ ...emptyFilterForm, district_id: "not-an-id" }, fields)).toEqual({ ok: false, problems: { district_id: "invalid" } });
    expect(formPathOf("filter.district_id")).toBe("district_id");
  });

  it("is named when Writ knows it, in either language", () => {
    const districts = new Map([[RIDING, "Example East"]]);
    expect(describeFilter({ district_id: RIDING }, { tags, fields, districts }, words("en"), "en")).toEqual(["in Example East"]);
    expect(describeFilter({ district_id: RIDING }, { tags, fields }, words("en"), "en")).toEqual(["in one riding"]);
    expect(describeFilter({ district_id: RIDING }, { tags, fields }, words("fr"), "fr")).toEqual(["dans une circonscription"]);
  });
});

describe("formPathOf", () => {
  it("places the API's field problems in the form", () => {
    expect(formPathOf("name")).toBe("name");
    expect(formPathOf("filter.city")).toBe("city");
    expect(formPathOf("filter.tag_ids[3]")).toBe("tag_ids");
    expect(formPathOf("filter.consent.status")).toBe("consent_channel");
    expect(formPathOf("filter.fields[2].value")).toBe("fields.2.value");
    expect(formPathOf("filter.fields[0].field_id")).toBe("fields.0.field_id");
    expect(formPathOf("something.else")).toBeNull();
  });
});

describe("describeFilter", () => {
  const names = { tags, fields };

  it("says each part in plain English", () => {
    expect(describeFilter(full, names, words("en"), "en")).toEqual([
      "in Lakeview",
      "with a postal code starting with K1A",
      "who prefer French",
      "opted in to email",
      "tagged “Volunteer” or “Lawn sign”",
      "whose “Ward” is North",
      "whose “Age” is 42",
      "whose “Member” is No",
      "whose “Since” is 2026-01-15",
      "whose “Note” is Prefers mornings",
      "with an email address",
      "without a phone number",
    ]);
  });

  it("says it in French too", () => {
    expect(describeFilter({ language: "en", consent: { channel: "sms", status: "opted_out" }, city: "Lakeview", tag_ids: [TAG_VOL] }, names, words("fr"), "fr")).toEqual([
      "à Lakeview",
      "qui préfèrent l’anglais",
      "ayant refusé les textos",
      "avec l’étiquette « Volunteer »",
    ]);
  });

  it("names every consent answer", () => {
    const t = words("en");
    expect(describeFilter({ consent: { channel: "phone", status: "not_asked" } }, names, t, "en")).toEqual(["never asked about calls"]);
    expect(describeFilter({ consent: { channel: "mail", status: "opted_out" } }, names, t, "en")).toEqual(["opted out of mail"]);
  });

  it("says when a tag or field has since been deleted", () => {
    const t = words("en");
    expect(describeFilter({ tag_ids: [TAG_GONE] }, names, t, "en")).toEqual(["with a tag that has since been deleted (no one matches)"]);
    // A deleted tag beside a live one changes nothing: it matches nobody.
    expect(describeFilter({ tag_ids: [TAG_GONE, TAG_VOL] }, names, t, "en")).toEqual(["tagged “Volunteer”"]);
    expect(describeFilter({ fields: [{ field_id: F_GONE, value: 1 }] }, names, t, "en")).toEqual(["with a custom field that has since been deleted (no one matches)"]);
  });

  it("sums a filter up in one sentence", () => {
    const t = words("en");
    expect(summarizeFilter({}, names, t, "en")).toBe("Everyone in Contacts.");
    expect(summarizeFilter({ language: "fr", city: "Lakeview" }, names, t, "en")).toBe("People in Lakeview and who prefer French.");
    expect(summarizeFilter({ language: "fr", city: "Lakeview" }, names, words("fr"), "fr")).toBe("Les personnes à Lakeview et qui préfèrent le français.");
  });
});
