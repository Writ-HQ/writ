import { readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { ADMIN_ACTIONS, ADMIN_TABS, ADMIN_TIME, activeAdminTab, adminActionKey } from "./admin";

describe("the admin panel's wording", () => {
  it("knows every action the API records", () => {
    const go = readFileSync(join(__dirname, "../../../../api/internal/adminlog/adminlog.go"), "utf8");
    const recorded = [...go.matchAll(/\s[A-Z]\w*\s+Action\s*=\s*"([a-z_]+\.[a-z_]+)"/g)].map((m) => m[1]);
    expect(recorded.length).toBeGreaterThan(0);
    expect([...recorded].sort()).toEqual([...ADMIN_ACTIONS].sort());
  });

  it("words every action and tab in both languages", () => {
    for (const messages of [en, fr]) {
      const actions = messages.App.admin.activity.actions as Record<string, string>;
      for (const a of ADMIN_ACTIONS) expect(actions[adminActionKey(a)!], a).toBeTruthy();
      const tabs = messages.App.admin.tabs as Record<string, string>;
      for (const t of ADMIN_TABS) expect(tabs[t.key], t.key).toBeTruthy();
    }
  });

  it("leaves an action it does not know as it is", () => {
    expect(adminActionKey("account.locked")).toBe("account__locked");
    expect(adminActionKey("something.new")).toBeNull();
  });

  it("finds the tab a page belongs to", () => {
    expect(activeAdminTab("/app/admin")).toBe("overview");
    expect(activeAdminTab("/app/admin/reviews")).toBe("reviews");
    expect(activeAdminTab("/app/admin/activity")).toBe("activity");
    expect(activeAdminTab("/app/admin/activity/x")).toBe("activity");
    expect(activeAdminTab("/app/settings")).toBeNull();
  });
});

describe("the admin panel's times", () => {
  it("are on Toronto's clock and say so, in both languages", () => {
    const at = new Date("2026-12-12T08:56:00Z");
    expect(new Intl.DateTimeFormat("en-CA", ADMIN_TIME).format(at)).toMatch(/3:56.*EST/);
    expect(new Intl.DateTimeFormat("fr-CA", ADMIN_TIME).format(at)).toMatch(/3 h 56.*HNE/);
  });
});
