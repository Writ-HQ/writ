import { describe, expect, it } from "vitest";

import {
  addressLines,
  displayPhone,
  emptyPerson,
  fieldFromText,
  fieldToText,
  fullName,
  initialsOf,
  personRequest,
  personToForm,
  toAddressInput,
  type CustomField,
  type Person,
} from "./people";

const field = (id: string, kind: CustomField["kind"], options: string[] = []): CustomField => ({ id, label: id, kind, options, created_at: "", updated_at: "" });
const fields = [field("f-ward", "choice", ["North", "South"]), field("f-age", "number"), field("f-yes", "yes_no"), field("f-date", "date")];

const person: Person = {
  id: "p1",
  first_name: "Avery",
  last_name: "Example",
  language: "fr",
  emails: ["avery@example.test"],
  phones: [{ number: "+16135550142", kind: "mobile" }],
  household: null,
  tags: [{ id: "t1", name: "Newsletter" }],
  consent: { email: "opted_in", sms: "not_asked", phone: "not_asked", mail: "opted_out" },
  fields: { "f-ward": "North", "f-yes": false },
  created_at: "",
  updated_at: "",
};

describe("names and numbers", () => {
  it("joins names and says when there is none", () => {
    expect(fullName(person)).toBe("Avery Example");
    expect(fullName({ first_name: " ", last_name: "" })).toBeNull();
    expect(initialsOf(person)).toBe("AE");
    expect(initialsOf({ first_name: "", last_name: "" })).toBe("?");
  });

  it("shows North American numbers the usual way and others as stored", () => {
    expect(displayPhone("+16135550142")).toBe("613-555-0142");
    expect(displayPhone("+442079460000")).toBe("+442079460000");
  });

  it("lays out an address, naming the country only outside Canada", () => {
    expect(addressLines({ line1: "1 Example St", line2: "Apt 2", city: "Ottawa", region: "ON", postal_code: "K1A 0A1", country: "CA" })).toEqual([
      "1 Example St, Apt 2",
      "Ottawa, ON  K1A 0A1",
    ]);
    expect(addressLines({ line1: "1 Example Rd", line2: null, city: "Springfield", region: null, postal_code: null, country: "US" })).toEqual([
      "1 Example Rd",
      "Springfield",
      "US",
    ]);
  });

  it("sends a typed address trimmed, upper-casing codes and leaving out blanks", () => {
    expect(toAddressInput({ line1: " 1 Example St ", line2: "", city: "Ottawa", region: "on", postal_code: "k1a 0a1", country: "" })).toEqual({
      line1: "1 Example St",
      city: "Ottawa",
      region: "ON",
      postal_code: "K1A 0A1",
      country: "CA",
    });
  });
});

describe("custom field values", () => {
  it("reads typed values by the field's kind", () => {
    expect(fieldFromText(field("a", "number"), "3,5")).toBe(3.5);
    expect(fieldFromText(field("a", "number"), "lots")).toBeUndefined();
    expect(fieldFromText(field("a", "date"), "2026-01-30")).toBe("2026-01-30");
    expect(fieldFromText(field("a", "date"), "30/01/2026")).toBeUndefined();
    expect(fieldFromText(field("a", "yes_no"), "no")).toBe(false);
    expect(fieldFromText(field("a", "choice", ["North"]), "East")).toBeUndefined();
    expect(fieldFromText(field("a", "text"), "  ")).toBeNull();
  });

  it("shows stored values as the form holds them", () => {
    expect(fieldToText("yes_no", true)).toBe("yes");
    expect(fieldToText("number", 12)).toBe("12");
    expect(fieldToText("text", null)).toBe("");
  });
});

describe("personRequest", () => {
  it("sends only what was typed when adding someone", () => {
    const values = { ...emptyPerson, first_name: " Avery ", emails: [{ value: "avery@example.test" }, { value: "" }], fields: { "f-age": "41" } };
    expect(personRequest(values, fields)).toEqual({
      ok: true,
      body: { first_name: "Avery", language: "unknown", emails: ["avery@example.test"], fields: { "f-age": 41 } },
    });
  });

  it("sends only what changed when editing, clearing emptied fields", () => {
    const before = personToForm(person, fields);
    const after = { ...before, last_name: "Sample", fields: { ...before.fields, "f-ward": "" } };
    expect(personRequest(after, fields, before)).toEqual({ ok: true, body: { last_name: "Sample", fields: { "f-ward": null } } });
  });

  it("sends nothing when nothing changed", () => {
    const before = personToForm(person, fields);
    expect(personRequest(before, fields, before)).toEqual({ ok: true, body: {} });
  });

  it("names the fields whose values do not suit them", () => {
    expect(personRequest({ ...emptyPerson, fields: { "f-age": "many", "f-ward": "East" } }, fields)).toEqual({ ok: false, badFields: ["f-ward", "f-age"] });
  });
});
