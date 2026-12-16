import { describe, expect, it } from "vitest";

import { checkPayer, checkRequest, formatCents, parseDollars, readPayToken } from "./payments";

describe("parseDollars", () => {
  it.each([
    ["25", 2500],
    ["25.5", 2550],
    ["25.50", 2550],
    ["25,50", 2550],
    ["$1,000", 100000],
    ["1 000,00 $", 100000],
    ["1,000.25", 100025],
  ])("reads %s", (typed, cents) => {
    expect(parseDollars(typed)).toBe(cents);
  });

  it.each(["", "abc", "25.505", "-5", "1e3", "25."])("refuses %s", (typed) => {
    expect(parseDollars(typed)).toBeNull();
  });
});

describe("checkRequest", () => {
  it("keeps the amount in range and the description to one line", () => {
    expect(checkRequest({ amount: "0.99", description: "Gift" })).toEqual({ ok: false, problems: { amount: "amountRange" } });
    expect(checkRequest({ amount: "100000.01", description: "Gift" })).toEqual({ ok: false, problems: { amount: "amountRange" } });
    expect(checkRequest({ amount: "25", description: "Two\nlines" })).toEqual({ ok: false, problems: { description: "description" } });
    expect(checkRequest({ amount: "25", description: " Spring appeal " })).toEqual({ ok: true, cents: 2500, description: "Spring appeal" });
  });
});

describe("formatCents", () => {
  it("words dollars in each language", () => {
    expect(formatCents(2550, "en")).toBe("$25.50");
    expect(formatCents(2550, "fr").replace(/\s/g, " ")).toBe("25,50 $");
  });
});

describe("readPayToken", () => {
  it("reads the token from the fragment", () => {
    expect(readPayToken("#AbCdEfGhIjKlMnOpQrSt_-0123")).toBe("AbCdEfGhIjKlMnOpQrSt_-0123");
    expect(readPayToken("AbCdEfGhIjKlMnOpQrSt")).toBe("AbCdEfGhIjKlMnOpQrSt");
  });

  it.each(["", "#", "#short", "#has space in it 0123456", "#plus+sign0123456789012", `#${"a".repeat(129)}`])("refuses %s", (hash) => {
    expect(readPayToken(hash)).toBeNull();
  });
});

describe("checkPayer", () => {
  it("takes an email with or without a name", () => {
    expect(checkPayer({ name: " Alex Tremblay ", email: " alex@example.ca " })).toEqual({ ok: true, name: "Alex Tremblay", email: "alex@example.ca" });
    expect(checkPayer({ name: "", email: "alex@example.ca" })).toEqual({ ok: true, name: "", email: "alex@example.ca" });
  });

  it.each(["", "alex", "alex@", "Alex <alex@example.ca>", "a@b.ca, c@d.ca", "alex @example.ca"])("refuses the email %s", (email) => {
    expect(checkPayer({ name: "", email })).toEqual({ ok: false, problems: { email: "email" } });
  });

  it("refuses a name too long or on two lines", () => {
    expect(checkPayer({ name: "a".repeat(301), email: "alex@example.ca" })).toEqual({ ok: false, problems: { name: "name" } });
    expect(checkPayer({ name: "Alex\nTremblay", email: "alex@example.ca" })).toEqual({ ok: false, problems: { name: "name" } });
  });
});
