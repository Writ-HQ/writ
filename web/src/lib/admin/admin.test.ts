import { readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import { ADMIN_ACTIONS, ADMIN_TABS, ADMIN_TIME, BILLING_STATUSES, WORKSPACE_KINDS, activeAdminTab, adminActionKey, inAdminPanel, workspaceFilterParams, workspaceFilters } from "./admin";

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
    expect(activeAdminTab("/app/admin/workspaces/01a26996-86f9-7e50-a72d-4fbbad2d4456")).toBe("workspaces");
    expect(activeAdminTab("/app/admin/activity")).toBe("activity");
    expect(activeAdminTab("/app/admin/activity/x")).toBe("activity");
    expect(activeAdminTab("/app/settings")).toBeNull();
    expect(inAdminPanel("/app/admin")).toBe(true);
    expect(inAdminPanel("/app/admin/workspaces/x")).toBe(true);
    expect(inAdminPanel("/app/administer")).toBe(false);
    expect(inAdminPanel("/app")).toBe(false);
  });
});

describe("the admin panel's times", () => {
  it("are on Toronto's clock and say so, in both languages", () => {
    const at = new Date("2026-12-12T08:56:00Z");
    expect(new Intl.DateTimeFormat("en-CA", ADMIN_TIME).format(at)).toMatch(/3:56.*EST/);
    expect(new Intl.DateTimeFormat("fr-CA", ADMIN_TIME).format(at)).toMatch(/3 h 56.*HNE/);
  });
});

describe("the workspace list's filters", () => {
  it("keeps only what the API takes", () => {
    expect(workspaceFilters({ q: "  Food Bank ", kind: "charity", plan: "trial", suspended: "yes", after: "c-1" })).toEqual({
      q: "Food Bank",
      kind: "charity",
      billing_status: "trial",
      suspended: true,
      cursor: "c-1",
    });
    expect(workspaceFilters({ q: "x".repeat(101), kind: "club", plan: "free", suspended: "maybe" })).toEqual({});
    expect(workspaceFilters({ suspended: "no", q: ["first", "second"] })).toEqual({ suspended: false, q: "first" });
  });

  it("goes back into the URL without the cursor", () => {
    expect(workspaceFilterParams({ q: "Food", kind: "charity", billing_status: "past_due", suspended: false, cursor: "c-1" }).toString()).toBe(
      "q=Food&kind=charity&plan=past_due&suspended=no",
    );
  });

  it("names every kind and plan in both languages", () => {
    for (const messages of [en, fr]) {
      for (const k of WORKSPACE_KINDS) expect(messages.App.newWorkspace.kinds[k], k).toBeTruthy();
      for (const s of BILLING_STATUSES) expect(messages.App.billing.status[s], s).toBeTruthy();
    }
  });
});
