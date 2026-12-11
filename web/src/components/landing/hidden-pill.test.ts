import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// A Pill is always inline-flex, which beats a plain `hidden` class: the
// button stays visible. On phones that pushed the menu button off the
// screen. Hide one at a size with, for example, `max-md:hidden`.
describe("Pill", () => {
  it("is never given a plain hidden class", () => {
    const src = join(import.meta.dirname, "..", "..");
    const wrong = readdirSync(src, { recursive: true, encoding: "utf8" })
      .filter((file) => file.endsWith(".tsx"))
      .filter((file) => /<Pill\b[^>]*className="(?:[^"]*\s)?hidden[\s"]/.test(readFileSync(join(src, file), "utf8")));
    expect(wrong).toEqual([]);
  });
});
