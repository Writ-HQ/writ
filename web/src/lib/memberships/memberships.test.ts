import { describe, expect, it } from "vitest";

import { amountOf, canAskPayment, canRenew, checkType, dayText, filtersFrom, listHref, listParams, termValue, typeName } from "./memberships";

describe("typeName", () => {
  it("uses the reader's language, or the other", () => {
    const t = { name_en: "Annual", name_fr: "Annuelle" };
    expect(typeName(t, "en")).toBe("Annual");
    expect(typeName(t, "fr")).toBe("Annuelle");
    expect(typeName({ name_en: "Annual", name_fr: null }, "fr")).toBe("Annual");
    expect(typeName({ name_en: null, name_fr: "Annuelle" }, "en")).toBe("Annuelle");
  });
});

describe("filtersFrom and listHref", () => {
  const type = "0193a5b2-7c1e-7d4f-9a3b-2f6e8d1c4b5a";

  it("keeps a known status and a type id, and drops the rest", () => {
    expect(filtersFrom({ status: "ending", type })).toEqual({ status: "ending", type });
    expect(filtersFrom({ status: "gone", type: "x" })).toEqual({ status: null, type: null });
    expect(filtersFrom({ status: ["active", "lapsed"] })).toEqual({ status: null, type: null });
  });

  it("links to the list with filters changed", () => {
    expect(listHref({ status: null, type: null })).toBe("/app/memberships");
    expect(listHref({ status: "lapsed", type }, { status: null })).toBe(`/app/memberships?type=${type}`);
    expect(listHref({ status: null, type: null }, { status: "ending" })).toBe("/app/memberships?status=ending");
    expect(listParams({ status: "lapsed", type }).toString()).toBe(`status=lapsed&type=${type}`);
  });
});

describe("amountOf", () => {
  it("is no amount when nothing is typed", () => {
    expect(amountOf("  ")).toEqual({ ok: true, cents: null });
  });

  it("reads dollars as typed", () => {
    expect(amountOf("25")).toEqual({ ok: true, cents: 2500 });
    expect(amountOf("25,50")).toEqual({ ok: true, cents: 2550 });
  });

  it("refuses what is not an amount or too large", () => {
    expect(amountOf("abc")).toEqual({ ok: false, problem: "amount" });
    expect(amountOf("100001")).toEqual({ ok: false, problem: "amountRange" });
  });
});

describe("checkType", () => {
  it("needs a name in one language at least", () => {
    expect(checkType({ nameEn: " ", nameFr: "", term: "12", price: "" })).toEqual({ ok: false, problems: { name: "name" } });
    expect(checkType({ nameEn: "", nameFr: " Annuelle ", term: "12", price: "" })).toEqual({
      ok: true,
      body: { name_en: null, name_fr: "Annuelle", term_months: 12, price_cents: null },
    });
  });

  it("takes a term for life and a price from $1", () => {
    expect(checkType({ nameEn: "Life", nameFr: "", term: "life", price: "250" })).toEqual({
      ok: true,
      body: { name_en: "Life", name_fr: null, term_months: null, price_cents: 25000 },
    });
    expect(checkType({ nameEn: "x", nameFr: "", term: "1", price: "0.50" })).toEqual({ ok: false, problems: { price: "priceRange" } });
    expect(checkType({ nameEn: "x", nameFr: "", term: "1", price: "lots" })).toEqual({ ok: false, problems: { price: "price" } });
  });

  it("round-trips terms through the select", () => {
    expect(termValue(null)).toBe("life");
    expect(termValue(6)).toBe("6");
  });
});

describe("what a membership allows", () => {
  it("asks for a payment only with a price, and not for life once paid", () => {
    expect(canAskPayment({ joined_on: null }, { price_cents: null, term_months: 12 })).toBe(false);
    expect(canAskPayment({ joined_on: "2026-01-01" }, { price_cents: 2500, term_months: 12 })).toBe(true);
    expect(canAskPayment({ joined_on: null }, { price_cents: 2500, term_months: null })).toBe(true);
    expect(canAskPayment({ joined_on: "2026-01-01" }, { price_cents: 2500, term_months: null })).toBe(false);
  });

  it("renews anything but a membership for life that has its term", () => {
    expect(canRenew({ joined_on: "2026-01-01", ends_on: null })).toBe(false);
    expect(canRenew({ joined_on: null, ends_on: null })).toBe(true);
    expect(canRenew({ joined_on: "2026-01-01", ends_on: "2027-01-01" })).toBe(true);
  });
});

describe("dayText", () => {
  it("formats the calendar day in UTC, so no time zone moves it", () => {
    let seen: { at: string; options: object } | null = null;
    const text = dayText(
      {
        dateTime: (d, options) => {
          seen = { at: d.toISOString(), options };
          return "ok";
        },
      },
      "2031-01-01",
    );
    expect(text).toBe("ok");
    expect(seen).toEqual({ at: "2031-01-01T12:00:00.000Z", options: { dateStyle: "medium", timeZone: "UTC" } });
  });
});
