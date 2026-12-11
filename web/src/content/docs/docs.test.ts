import { describe, expect, it } from "vitest";

import { en } from "./en";
import { fr } from "./fr";
import { anchor, parseDoc, toMarkdown } from "./markdown";
import { DOC_SLUGS, type DocSlug } from "./nav";

const pages = { en, fr };

// Every page a link may go to besides the documentation's own.
const ELSEWHERE = ["/contact", "/privacy", "/signup"];

describe("the documentation", () => {
  it.each(DOC_SLUGS)("has the same shape in both languages: %s", (slug) => {
    const shape = (d: ReturnType<typeof parseDoc>) =>
      [d.intro, ...d.sections.map((s) => s.blocks)].map((blocks) =>
        blocks.map((b) => [b.kind, b.kind === "list" ? b.items.length : b.kind === "steps" ? b.steps.length : b.kind === "table" ? b.rows.length : 1]),
      );
    expect(shape(parseDoc(fr[slug].body))).toEqual(shape(parseDoc(en[slug].body)));
    expect(fr[slug].description).not.toBe(en[slug].description);
  });

  it.each(Object.entries(pages))("links only to pages that exist: %s", (_, language) => {
    for (const slug of DOC_SLUGS) {
      for (const [, href = ""] of language[slug].body.matchAll(/\]\(([^)]+)\)/g)) {
        expect(ELSEWHERE.includes(href) || DOC_SLUGS.includes(href.replace("/docs/", "") as DocSlug), `${slug}: ${href}`).toBe(true);
      }
    }
  });

  it.each(Object.entries(pages))("gives every step and note a title, every row its cells and every section its own anchor: %s", (_, language) => {
    for (const slug of DOC_SLUGS) {
      const { intro, sections } = parseDoc(language[slug].body);
      const ids = sections.map((s) => s.id);
      expect(new Set(ids).size).toBe(ids.length);
      for (const b of [intro, ...sections.map((s) => s.blocks)].flat()) {
        if (b.kind === "steps") expect(b.steps.every((s) => s.title && s.text)).toBe(true);
        if (b.kind === "note") expect(b.title && b.text).toBeTruthy();
        if (b.kind === "table") expect(b.rows.every((r) => r.length === b.head.length)).toBe(true);
      }
    }
  });
});

describe("reading a page", () => {
  const body = "Hello.\n\n## À faire\n1. **One** first\n2. **Two** second\n- a\n>! **Tip** try\n| h |\n| c |\n";

  it("finds its sections and blocks", () => {
    expect(parseDoc(body)).toEqual({
      intro: [{ kind: "text", text: "Hello." }],
      sections: [
        {
          id: "a-faire",
          title: "À faire",
          blocks: [
            { kind: "steps", steps: [{ title: "One", text: "first" }, { title: "Two", text: "second" }] },
            { kind: "list", items: ["a"] },
            { kind: "note", tip: true, title: "Tip", text: "try" },
            { kind: "table", head: ["h"], rows: [["c"]] },
          ],
        },
      ],
    });
  });

  it("writes it back as standard Markdown", () => {
    expect(toMarkdown({ title: "T", description: "D", body })).toContain("## À faire\n\n1. **One** first\n2. **Two** second");
    expect(anchor("Qu’est-ce qu’un « cas »?")).toBe("qu-est-ce-qu-un-cas");
  });
});
