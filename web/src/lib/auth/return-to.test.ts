import { describe, expect, it } from "vitest";

import { isAppPath, localeOr, safeReturnTo } from "./return-to";

describe("safeReturnTo", () => {
  it.each([
    ["/en/app", "/en/app"],
    ["/fr/app/contacts", "/fr/app/contacts"],
    ["/en/app/contacts?tag=volunteer&page=2", "/en/app/contacts?tag=volunteer&page=2"],
    ["/fr", "/fr"],
  ])("keeps a path on this site: %s", (value, expected) => {
    expect(safeReturnTo(value, "en")).toBe(expected);
  });

  it.each([
    ["missing", null],
    ["empty", ""],
    ["another site", "https://example.com/en/app"],
    ["a protocol-relative URL", "//example.com/en/app"],
    ["a backslash, read by browsers as a slash", "/\\example.com/en/app"],
    ["a scheme", "javascript:alert(1)"],
    ["a relative path", "en/app"],
    ["no locale", "/app"],
    ["an unknown locale", "/de/app"],
    ["dot segments leaving the locale", "/en/../app"],
    ["a control character", "/en/app\r\nSet-Cookie: x=1"],
    ["a fragment", "/en/app#top"],
    ["something very long", "/en/app?" + "a".repeat(3000)],
  ])("falls back to the app's home for %s", (_, value) => {
    expect(safeReturnTo(value, "fr")).toBe("/fr/app");
  });
});

describe("isAppPath", () => {
  it.each(["/en/app", "/fr/app", "/en/app/", "/fr/app/contacts", "/en/app/settings/team"])("matches %s", (path) => {
    expect(isAppPath(path)).toBe(true);
  });

  it.each(["/", "/en", "/en/apple", "/en/preview", "/app", "/de/app", "/en/login", "/api/auth/login"])("does not match %s", (path) => {
    expect(isAppPath(path)).toBe(false);
  });
});

describe("localeOr", () => {
  it("accepts supported locales and falls back to English", () => {
    expect(localeOr("fr")).toBe("fr");
    expect(localeOr("en")).toBe("en");
    expect(localeOr("de")).toBe("en");
    expect(localeOr(null)).toBe("en");
  });
});
