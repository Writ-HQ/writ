import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Writ does not connect to WhatsApp: WhatsApp's Business Messaging Policy
// prohibits political use, by Writ's customers and by companies serving
// them (CLAUDE.md; docs/product-plan.md, Guardrails). So the site must not
// promise it. This test fails if WhatsApp appears in any user-facing
// string or as a label or logo in the landing page's components.

const web = join(import.meta.dirname, "..", "..", "..");

describe("no WhatsApp on the site", () => {
  it.each(["en", "fr"])("is not in the %s messages", (locale) => {
    const text = readFileSync(join(web, "messages", `${locale}.json`), "utf8");
    expect(text).not.toMatch(/whats\s*app/i);
  });

  it("is not a label or logo in the landing page", () => {
    const dir = join(web, "src", "components", "landing");
    for (const file of readdirSync(dir).filter((f) => f.endsWith(".tsx") || f.endsWith(".ts"))) {
      if (file.endsWith(".test.ts")) continue;
      const source = readFileSync(join(dir, file), "utf8");
      // Comments may explain why it is absent; strings and keys may not name it.
      expect(source, file).not.toMatch(/["'`]whats\s*app["'`]/i);
      expect(source, file).not.toMatch(/^\s*whatsapp\s*:/im);
    }
  });

  it("is not in the band's list of platforms", () => {
    const source = readFileSync(join(web, "src", "lib", "built-with.ts"), "utf8");
    expect(source).not.toMatch(/whats\s*app/i);
  });
});
