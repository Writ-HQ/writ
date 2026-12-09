import { existsSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { sections, visibleSections } from "./sections";

const keys = (role: Parameters<typeof visibleSections>[0]) => visibleSections(role).map((s) => s.key);

describe("visibleSections", () => {
  it("shows the preview everything", () => {
    expect(keys(undefined)).toHaveLength(10);
  });

  it("shows owners everything", () => {
    expect(keys("owner")).toHaveLength(10);
  });

  it("shows Auto-replies to everyone who reads the inbox", () => {
    expect(keys("staff")).toContain("replies");
    expect(keys("volunteer")).not.toContain("replies");
  });

  it("shows volunteers only their lists", () => {
    expect(keys("volunteer")).toEqual(["overview", "contacts", "settings"]);
  });

  it("shows staff the day-to-day sections", () => {
    expect(keys("staff")).toEqual(expect.arrayContaining(["casework", "contacts", "inbox", "posts", "email", "forms"]));
  });

  it("shows someone in no workspace only what needs none", () => {
    expect(keys(null)).toEqual(["overview", "settings"]);
  });
});

// There is no placeholder page for unbuilt sections any more: every link in
// the sidebar must lead to a real page.
describe("sections", () => {
  const app = join(import.meta.dirname, "..", "..", "app", "[locale]", "app");
  it.each(sections.map((s) => [s.key, s.href] as const))("%s has a page", (_key, href) => {
    const rest = href.replace(/^\/app\/?/, "");
    expect(existsSync(join(app, rest, "page.tsx"))).toBe(true);
  });
});
