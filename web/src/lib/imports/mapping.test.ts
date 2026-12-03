import { describe, expect, it } from "vitest";

import { initialChoices, isOfficeExport, toMapping, type ImportColumn } from "./mapping";

const col = (index: number, name: string, suggested: ImportColumn["suggested"] = null): ImportColumn => ({ index, name, suggested });

describe("initialChoices", () => {
  it("takes the headers' suggestions, but never one target twice", () => {
    const columns = [col(0, "First", "first_name"), col(1, "Given name", "first_name"), col(2, "Email", "email"), col(3, "Email 2", "email"), col(4, "Notes")];
    expect(initialChoices(columns, null)).toEqual(["first_name", "ignore", "email", "email", "ignore"]);
  });

  it("keeps a mapping already sent, fields included", () => {
    const columns = [col(0, "Ward"), col(1, "Name", "first_name")];
    expect(initialChoices(columns, [{ column: 0, target: "field", field_id: "f1" }])).toEqual(["field:f1", "ignore"]);
  });
});

describe("toMapping", () => {
  const columns = [col(0, "A"), col(1, "B"), col(2, "C")];

  it("sends what each column holds, leaving out the ignored", () => {
    expect(toMapping(columns, ["first_name", "ignore", "field:f1"])).toEqual({
      ok: true,
      mapping: [
        { column: 0, target: "first_name" },
        { column: 2, target: "field", field_id: "f1" },
      ],
    });
  });

  it("allows several email and phone columns", () => {
    expect(toMapping(columns, ["email", "email", "phone"]).ok).toBe(true);
  });

  it("refuses a mapping with no names, emails or phones", () => {
    expect(toMapping(columns, ["city", "ignore", "ignore"])).toEqual({ ok: false, problems: [{ kind: "nothing" }] });
  });

  it("refuses one target, or one field, in two columns", () => {
    expect(toMapping(columns, ["last_name", "last_name", "field:f1"])).toEqual({ ok: false, problems: [{ kind: "twice", columns: [0, 1] }] });
    expect(toMapping(columns, ["email", "field:f1", "field:f1"])).toEqual({ ok: false, problems: [{ kind: "twice", columns: [1, 2] }] });
  });
});

describe("isOfficeExport", () => {
  it("spots the marker, with or without a byte-order mark", () => {
    expect(isOfficeExport("# Writ office export\nFirst name")).toBe(true);
    expect(isOfficeExport("﻿# Writ office export")).toBe(true);
    expect(isOfficeExport("First name,Last name")).toBe(false);
  });
});
