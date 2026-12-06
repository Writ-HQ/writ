import { describe, expect, it } from "vitest";

import { keptCount, parseCaseNumber, subjectTag } from "./email";

describe("subjectTag", () => {
  it("names the case in the language of the page", () => {
    expect(subjectTag(12, "en")).toBe("[Case #12]");
    expect(subjectTag(12, "fr")).toBe("[Dossier no 12]");
  });
});

describe("parseCaseNumber", () => {
  it("reads a number typed by hand", () => {
    expect(parseCaseNumber("12")).toBe(12);
    expect(parseCaseNumber(" #12 ")).toBe(12);
    expect(parseCaseNumber("# 7")).toBe(7);
  });
  it("refuses anything else", () => {
    for (const s of ["", "0", "-3", "12a", "1.5", "Case 12", "1234567890123"]) expect(parseCaseNumber(s)).toBeNull();
  });
});

describe("keptCount", () => {
  it("counts the attachments that become documents", () => {
    const a = (kept: boolean) => ({ name: "x", content_type: "application/pdf", byte_size: 1, kept });
    expect(keptCount({ attachments: [a(true), a(false), a(true)] })).toBe(2);
    expect(keptCount({ attachments: [] })).toBe(0);
  });
});
