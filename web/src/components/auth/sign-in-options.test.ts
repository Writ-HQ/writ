import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// The sign-in and sign-up pages offer one way in: continuing to Writ's own
// sign-in page (Zitadel). Google and Facebook buttons were removed while
// they were not connected to anything (issue #83); bring them back only as
// Zitadel identity providers that work (docs/before-launch.md).

const web = join(import.meta.dirname, "..", "..", "..");
const read = (...p: string[]) => readFileSync(join(web, ...p), "utf8");

describe("sign-in options", () => {
  it.each(["login", "signup"])("the %s page has no Google or Facebook button", (page) => {
    const source = read("src", "app", "[locale]", page, "page.tsx");
    expect(source).not.toMatch(/SocialLogin|google|facebook/i);
  });

  it.each(["en", "fr"])("the %s Auth strings have no social sign-in wording", (locale) => {
    const auth = (JSON.parse(read("messages", `${locale}.json`)) as { Auth: Record<string, unknown> }).Auth;
    expect(auth).not.toHaveProperty("social");
    expect(auth).not.toHaveProperty("notConnected");
  });
});
