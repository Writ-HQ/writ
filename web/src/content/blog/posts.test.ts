import { existsSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import { DOC_SLUGS } from "../docs/nav";
import { parseDoc } from "../docs/markdown";
import { LEGAL_DOCS } from "../legal/types";

import { POST_SLUGS, posts, readingMinutes } from "./posts";

const app = join(__dirname, "../../app/[locale]");

/** Where a link inside a post can go: a page of the site's own. */
function linksTo(href: string): boolean {
  const path = href.split("#")[0] ?? "";
  if (path.startsWith("/docs/")) return (DOC_SLUGS as string[]).includes(path.slice("/docs/".length));
  if (path.startsWith("/blog/")) return POST_SLUGS.includes(path.slice("/blog/".length));
  if ((LEGAL_DOCS as readonly string[]).includes(path.slice(1))) return true;
  return /^\/[a-z-]+$/.test(path) && existsSync(join(app, path.slice(1), "page.tsx"));
}

describe("the blog", () => {
  it("is in order, newest first, with good dates and unique slugs", () => {
    const dates = posts.map((p) => p.date);
    expect(dates.every((d) => /^\d{4}-\d{2}-\d{2}$/.test(d) && !Number.isNaN(Date.parse(d)))).toBe(true);
    expect(dates).toEqual([...dates].sort().reverse());
    expect(new Set(POST_SLUGS).size).toBe(posts.length);
    expect(POST_SLUGS.every((s) => /^[a-z0-9]+(-[a-z0-9]+)*$/.test(s))).toBe(true);
  });

  it.each(posts.map((p) => [p.slug, p] as const))("says the same in both languages: %s", (_, p) => {
    for (const text of [p.en, p.fr]) expect(text.title && text.description && text.body.trim()).toBeTruthy();
    expect(p.fr.title).not.toBe(p.en.title);
    expect(p.fr.description).not.toBe(p.en.description);
    // The same shape: the same sections, each with the same kinds of block.
    const shape = (body: string) => {
      const { intro, sections } = parseDoc(body);
      return [intro.map((b) => b.kind), ...sections.map((s) => s.blocks.map((b) => b.kind))];
    };
    expect(shape(p.fr.body)).toEqual(shape(p.en.body));
    expect(parseDoc(p.en.body).sections.length).toBeGreaterThan(0);
  });

  it.each(posts.map((p) => [p.slug, p] as const))("links only to pages that exist: %s", (_, p) => {
    for (const body of [p.en.body, p.fr.body]) {
      for (const [, href] of body.matchAll(/\]\(([^)]+)\)/g)) expect(linksTo(href ?? ""), href).toBe(true);
    }
  });

  it("counts reading time in whole minutes, at least one", () => {
    expect(readingMinutes("a few words")).toBe(1);
    expect(readingMinutes("word ".repeat(660))).toBe(3);
    for (const p of posts) expect(readingMinutes(p.en.body)).toBeGreaterThanOrEqual(1);
  });
});
