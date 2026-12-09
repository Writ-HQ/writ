import { describe, expect, it } from "vitest";

import { eventTypes } from "../../lib/workspace/webhooks";

import { en } from "./en";
import { fr } from "./fr";
import { samples } from "./samples";
import type { Block, DevGuide } from "./types";

// The French guide must match the English one section for section, with
// the same code, so a developer reading either learns the same things.

const shape = (b: Block) =>
  typeof b === "string" ? "p" : "list" in b ? `list:${b.list.length}` : "code" in b ? `code:${b.code}` : `table:${b.table.head.length}x${b.table.rows.length}`;

const texts = (b: Block): string[] =>
  typeof b === "string" ? [b] : "list" in b ? b.list : "code" in b ? [] : [...b.table.head, ...b.table.rows.flat()];

const strings = (g: DevGuide): string[] => [
  g.title,
  g.description,
  ...g.intro,
  g.contents,
  g.reference,
  g.apiUrlUnknown,
  ...g.sections.flatMap((s) => [s.title, ...s.body.flatMap(texts)]),
];

/** The `code` spans and {tokens} of each section, in order. */
const literals = (g: DevGuide) =>
  [g.intro, ...g.sections.map((s) => s.body.flatMap(texts))].map((t) => t.join(" ").match(/`[^`]+`|\{\w+\}/g) ?? []);

describe("developer guide", () => {
  it("has the same structure in English and French", () => {
    const outline = (g: DevGuide) => g.sections.map((s) => [s.id, s.body.map(shape)]);
    expect(outline(fr)).toEqual(outline(en));
  });

  it("names the same code, fields and events in both languages", () => {
    expect(literals(fr)).toEqual(literals(en));
  });

  it("has no empty text and only the {apiUrl} token", () => {
    for (const g of [en, fr]) {
      for (const s of strings(g)) expect(s.trim()).not.toBe("");
      for (const m of strings(g).join(" ").matchAll(/\{(\w+)\}/g)) expect(m[1]).toBe("apiUrl");
    }
  });

  it("lists every webhook event", () => {
    const named = new Set(en.sections.flatMap((s) => s.body.flatMap(texts)).flatMap((t) => [...t.matchAll(/`([a-z]+\.[a-z]+)`/g)].map((m) => m[1])));
    for (const type of eventTypes) expect(named).toContain(type);
  });

  it("uses every sample", () => {
    const used = en.sections.flatMap((s) => s.body.flatMap((b) => (typeof b === "object" && "code" in b ? [b.code] : [])));
    expect(used.sort()).toEqual(Object.keys(samples).sort());
  });
});
