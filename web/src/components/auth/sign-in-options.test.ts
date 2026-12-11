import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Google, Microsoft and Facebook buttons appear only where they work: on
// Writ's own pages, for the providers set up in Zitadel, which the API
// lists (decision 0069, phase 5). Buttons connected to nothing were removed
// once (issue #83).

const page = (name: string) => readFileSync(join(import.meta.dirname, "..", "..", "app", "[locale]", name, "page.tsx"), "utf8");

describe("sign-in options", () => {
  it.each(["login", "signup"])("the %s page offers only the providers the API lists", (name) => {
    const source = page(name);
    expect(source).toContain("providers = request.data.providers");
    expect(source).not.toMatch(/google|microsoft|facebook/i);
  });
});
