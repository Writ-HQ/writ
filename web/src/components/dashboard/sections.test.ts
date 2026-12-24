import { existsSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { allowed, sections, visibleSections } from "./sections";

const keys = (role: Parameters<typeof visibleSections>[0]) => visibleSections(role).map((s) => s.key);

describe("visibleSections", () => {
  it("shows the preview everything", () => {
    expect(keys(undefined)).toHaveLength(20);
  });

  it("shows owners everything their workspace's packs allow", () => {
    expect(keys("owner")).toHaveLength(16);
    expect(visibleSections("owner", ["payments"]).map((s) => s.key)).toContain("payments");
  });

  it("shows Payments to staff in a workspace that takes them, never to volunteers", () => {
    expect(visibleSections("staff", ["nonprofit", "payments"]).map((s) => s.key)).toContain("payments");
    expect(visibleSections("staff", ["political"]).map((s) => s.key)).not.toContain("payments");
    expect(visibleSections("volunteer", ["payments"]).map((s) => s.key)).not.toContain("payments");
  });

  it("shows Memberships to owners, admins and staff of a workspace with the nonprofit pack", () => {
    expect(visibleSections("staff", ["nonprofit", "payments"]).map((s) => s.key)).toContain("memberships");
    expect(visibleSections("owner", ["business", "payments"]).map((s) => s.key)).not.toContain("memberships");
    expect(visibleSections("volunteer", ["nonprofit"]).map((s) => s.key)).not.toContain("memberships");
  });

  it("shows Petitions to owners, admins and staff of a workspace with the petitions pack", () => {
    expect(visibleSections("staff", ["political", "petitions"]).map((s) => s.key)).toContain("petitions");
    expect(visibleSections("owner", ["political"]).map((s) => s.key)).not.toContain("petitions");
    expect(visibleSections("volunteer", ["petitions"]).map((s) => s.key)).not.toContain("petitions");
  });

  it("shows Shifts to owners, admins and staff of a workspace with the nonprofit pack", () => {
    expect(visibleSections("staff", ["nonprofit"]).map((s) => s.key)).toContain("shifts");
    expect(visibleSections("owner", ["political"]).map((s) => s.key)).not.toContain("shifts");
    expect(visibleSections("volunteer", ["nonprofit"]).map((s) => s.key)).not.toContain("shifts");
  });

  it("shows Auto-replies to everyone who reads the inbox", () => {
    expect(keys("staff")).toContain("replies");
    expect(keys("volunteer")).not.toContain("replies");
  });

  it("shows volunteers only their lists and their role in the team", () => {
    expect(keys("volunteer")).toEqual(["overview", "contacts", "team", "settings"]);
  });

  it("shows staff the day-to-day sections", () => {
    expect(keys("staff")).toEqual(expect.arrayContaining(["casework", "tasks", "contacts", "inbox", "posts", "email", "forms"]));
  });

  it("shows someone in no workspace only what needs none", () => {
    expect(keys(null)).toEqual(["overview", "settings"]);
  });

  it("shows every kind the shared core, whatever its packs", () => {
    expect(visibleSections("owner", ["charity_receipts"]).map((s) => s.key)).toEqual(keys("owner"));
    expect(visibleSections("owner", ["business"]).map((s) => s.key)).toEqual(keys("owner"));
  });
});

describe("allowed", () => {
  const receipts = { key: "receipts", needs: "person.read", pack: "charity_receipts" } as const;

  it("needs the pack as well as the permission", () => {
    expect(allowed(receipts, "owner", ["nonprofit", "charity_receipts"])).toBe(true);
    expect(allowed(receipts, "owner", ["nonprofit"])).toBe(false);
    expect(allowed(receipts, "owner", [])).toBe(false);
    expect(allowed(receipts, "volunteer", ["charity_receipts"])).toBe(false);
  });

  it("needs only the pack for a section open to every role", () => {
    expect(allowed({ key: "canvass", pack: "political" }, null, ["political"])).toBe(true);
    expect(allowed({ key: "canvass", pack: "political" }, "owner", ["business"])).toBe(false);
  });

  it("puts only Petitions, Payments, Memberships and Shifts in a pack", () => {
    expect(sections.filter((s) => "pack" in s).map((s) => s.key)).toEqual(["petitions", "payments", "memberships", "shifts"]);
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

describe("chosen sections", () => {
  it("hides the sections a workspace chose not to show, never the core ones", () => {
    const shown = visibleSections("owner", ["nonprofit"], ["email"]).map((s) => s.key);
    expect(shown).toEqual(["overview", "ask", "contacts", "team", "email", "integrations", "settings"]);
  });

  it("shows every section a role may use when the workspace chose none", () => {
    expect(visibleSections("owner", [], null).map((s) => s.key)).toEqual(keys("owner"));
  });

  it("never shows a section the role may not use, even when chosen", () => {
    expect(visibleSections("volunteer", [], ["casework"]).map((s) => s.key)).not.toContain("casework");
  });
});
