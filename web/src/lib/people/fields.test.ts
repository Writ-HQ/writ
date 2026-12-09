import { describe, expect, it } from "vitest";

import { checkField, checkOptions, cleanName, isFieldKind, MAX_OPTIONS, optionsFromText, optionsToText } from "./fields";

describe("optionsFromText", () => {
  it("reads one option per line, trimmed, without blank lines", () => {
    expect(optionsFromText("  Morning \n\nAfternoon\r\nEvening\n")).toEqual(["Morning", "Afternoon", "Evening"]);
  });

  it("round-trips with optionsToText", () => {
    expect(optionsFromText(optionsToText(["A", "B"]))).toEqual(["A", "B"]);
  });
});

describe("checkOptions", () => {
  it("needs at least one", () => expect(checkOptions([])).toBe("required"));
  it("allows at most 50", () => expect(checkOptions(Array.from({ length: MAX_OPTIONS + 1 }, (_, i) => `o${i}`))).toBe("too_many"));
  it("refuses an option over 60 characters", () => expect(checkOptions(["x".repeat(61)])).toBe("too_long"));
  it("refuses the same option twice", () => expect(checkOptions(["Yes", "Yes"])).toBe("repeated"));
  it("accepts a good list", () => expect(checkOptions(["Morning", "Evening"])).toBeUndefined());
});

describe("checkField", () => {
  it("needs a label", () => expect(checkField({ label: "  ", kind: "text", options: [] })).toEqual({ label: "required" }));
  it("refuses a label over 60 characters", () => expect(checkField({ label: "x".repeat(61), kind: "text", options: [] })).toEqual({ label: "too_long" }));
  it("ignores options on kinds that have none", () => expect(checkField({ label: "Ward", kind: "number", options: [] })).toEqual({}));
  it("needs options on a choice field", () => expect(checkField({ label: "Best time", kind: "choice", options: [] })).toEqual({ options: "required" }));
});

describe("cleanName", () => {
  it("trims", () => expect(cleanName("  Housing ", 50)).toBe("Housing"));
  it("refuses blank", () => expect(cleanName("   ", 50)).toBeNull());
  it("refuses too long", () => expect(cleanName("x".repeat(51), 50)).toBeNull());
});

describe("isFieldKind", () => {
  it("knows the API's kinds only", () => {
    expect(isFieldKind("yes_no")).toBe(true);
    expect(isFieldKind("email")).toBe(false);
  });
});
