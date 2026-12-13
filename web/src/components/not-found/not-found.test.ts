import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

// The site's own 404s: one for the public website and one inside the
// signed-in app, each reached both by notFound() and by an address that
// matches no page.
const app = join(import.meta.dirname, "..", "..", "app", "[locale]");

describe("not-found pages", () => {
  it.each([
    ["the public website", app],
    ["the signed-in app", join(app, "app")],
  ])("%s has a not-found page and a catch-all that calls notFound()", (_, dir) => {
    expect(existsSync(join(dir, "not-found.tsx"))).toBe(true);
    const catchAll = readFileSync(join(dir, "[...rest]", "page.tsx"), "utf8");
    expect(catchAll).toMatch(/notFound\(\)/);
  });

  it("keeps the app's 404 inside the app's shell", () => {
    const page = readFileSync(join(app, "app", "not-found.tsx"), "utf8");
    expect(page).toContain("AppNotFound");
    expect(page).not.toContain("NotFoundPage");
  });
});
