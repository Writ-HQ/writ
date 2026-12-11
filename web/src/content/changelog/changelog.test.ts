import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { entries, TAGS } from "./entries";

describe("the changelog", () => {
  it("is in order, newest first, with one entry a day", () => {
    const dates = entries.map((e) => e.date);
    expect(dates.every((d) => /^\d{4}-\d{2}-\d{2}$/.test(d))).toBe(true);
    expect(dates).toEqual([...new Set(dates)].sort().reverse());
  });

  it.each(entries.map((e) => [e.date, e] as const))("says the same in both languages: %s", (_, e) => {
    expect(e.fr.items).toHaveLength(e.en.items.length);
    expect(e.fr.title).not.toBe(e.en.title);
    expect([e.en, e.fr].every((x) => x.title && x.items.length && x.items.every(Boolean))).toBe(true);
  });

  it("has a name for every tag", () => {
    for (const messages of [en, fr]) expect(Object.keys(messages.Changelog.tags).sort()).toEqual([...TAGS].sort());
  });
});
