import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import fr from "../../../messages/fr.json";
import {
  ADMIN_ACTIONS,
  ADMIN_TABS,
  ADMIN_TIME,
  BILLING_STATUSES,
  BOUNCE_LIMIT,
  COMPLAINT_LIMIT,
  ERROR_SERVICES,
  ERROR_STATUSES,
  JOB_STATES,
  PROVIDER_MODES,
  PURGE_COUNTS,
  WORKSPACE_KINDS,
  accountFilterParams,
  accountFilters,
  activeAdminTab,
  adminActionKey,
  canCancelJob,
  canRetryJob,
  errorChanges,
  errorFilterParams,
  errorFilters,
  errorWhere,
  eventKey,
  inAdminPanel,
  jobStateParam,
  providerModeKey,
  purgeRemoved,
  rateLevel,
  workspaceFilterParams,
  workspaceFilters,
} from "./admin";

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
    expect(activeAdminTab("/app/admin/accounts/01a266ec-f789-788f-8c6f-e5c19a7d7c70/report")).toBe("accounts");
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

describe("the account list's filters", () => {
  it("keeps only what the API takes, and never a search", () => {
    expect(accountFilters({ status: "locked", admin: "no", workspace: "none", after: "c-1", q: "someone@example.test" })).toEqual({
      status: "locked",
      platform_admin: false,
      no_workspace: true,
      cursor: "c-1",
    });
    expect(accountFilters({ status: "gone", admin: "maybe", workspace: ["some", "none"] })).toEqual({ no_workspace: false });
  });

  it("writes them back for the pager", () => {
    expect(accountFilterParams({ status: "closed", platform_admin: true, no_workspace: false, cursor: "c-1" }).toString()).toBe("status=closed&admin=yes&workspace=some");
  });
});

describe("an account's security events", () => {
  it("words every type the database allows, in both languages", () => {
    const dir = join(__dirname, "../../../../api/db/migrations");
    const last = readdirSync(dir)
      .filter((f) => readFileSync(join(dir, f), "utf8").includes("security_events_event_type_check"))
      .sort()
      .at(-1)!;
    const up = readFileSync(join(dir, last), "utf8").split("-- +goose Down")[0] ?? "";
    const check = up.slice(up.lastIndexOf("security_events_event_type_check"));
    const types = [...check.slice(0, check.indexOf("));")).matchAll(/'([a-z_]+\.[a-z_]+)'/g)].map((m) => m[1] ?? "");
    expect(types).toContain("account.closed");
    for (const messages of [en, fr]) {
      const worded = messages.App.admin.accounts.eventTypes as Record<string, string>;
      const has = (key: string) => key in worded;
      for (const type of types) expect(eventKey(type, has), type).not.toBeNull();
      expect(eventKey("something.new", has)).toBeNull();
    }
  });
});

describe("system health", () => {
  const api = (path: string) => readFileSync(join(__dirname, "../../../../api", path), "utf8");

  it("words every count a purge run records, and every mode, state and provider", () => {
    const go = api("internal/purge/runs.go");
    const counted = [...go.slice(go.indexOf("func (p Purged) Counts()")).matchAll(/^\t\t"([a-z_]+)":/gm)].map((m) => m[1]);
    expect(counted.length).toBeGreaterThan(0);
    expect([...counted].sort()).toEqual([...PURGE_COUNTS].sort());
    for (const messages of [en, fr]) {
      const sys = messages.App.admin.system;
      for (const k of PURGE_COUNTS) expect((sys.purge.counts as Record<string, string>)[k], k).toBeTruthy();
      for (const m of PROVIDER_MODES) expect((sys.modes as Record<string, string>)[providerModeKey(m)!], m).toBeTruthy();
      for (const st of JOB_STATES) expect((sys.jobs.states as Record<string, string>)[st], st).toBeTruthy();
    }
    expect(providerModeKey("stand-in")).toBe("stand_in");
    expect(providerModeKey("something-new")).toBeNull();
  });

  it("uses the API's limits", () => {
    const go = api("internal/platform/system.go");
    expect(go).toContain(`bounceLimit    = ${BOUNCE_LIMIT}`);
    expect(go).toContain(`complaintLimit = ${COMPLAINT_LIMIT}`);
  });

  it("says how near a rate is to its limit", () => {
    expect(rateLevel(0, 0, BOUNCE_LIMIT)).toBe("ok");
    expect(rateLevel(2, 100, BOUNCE_LIMIT)).toBe("ok");
    expect(rateLevel(3, 100, BOUNCE_LIMIT)).toBe("near");
    expect(rateLevel(5, 100, BOUNCE_LIMIT)).toBe("over");
    expect(rateLevel(1, 1000, COMPLAINT_LIMIT)).toBe("over");
    expect(rateLevel(1, 2000, COMPLAINT_LIMIT)).toBe("near");
  });

  it("offers retry and cancel as the API allows them", () => {
    expect(JOB_STATES.filter(canRetryJob)).toEqual(["retrying", "failed", "cancelled"]);
    expect(JOB_STATES.filter(canCancelJob)).toEqual(["waiting", "scheduled", "retrying", "pending"]);
  });

  it("reads the job list's state from the URL", () => {
    expect(jobStateParam({ state: "failed" })).toBe("failed");
    expect(jobStateParam({ state: ["waiting", "failed"] })).toBe("waiting");
    expect(jobStateParam({ state: "lost" })).toBeUndefined();
    expect(jobStateParam({})).toBeUndefined();
  });

  it("adds up the rows a run removed, leaving out the workspaces it went through", () => {
    expect(purgeRemoved({ tenants: 12, people: 3, audit_events: 40 })).toBe(43);
    expect(purgeRemoved({})).toBe(0);
  });

  it("finds the system and jobs tabs", () => {
    expect(activeAdminTab("/app/admin/invitations")).toBe("invitations");
    expect(activeAdminTab("/app/admin/system")).toBe("system");
    expect(activeAdminTab("/app/admin/jobs")).toBe("jobs");
    expect(activeAdminTab("/app/admin/errors/01a26b66-0aa1-77d5-aae4-7186dc030c87")).toBe("errors");
  });
});

describe("the error list's filters", () => {
  it("shows open errors unless the URL says otherwise, and keeps only values the API takes", () => {
    expect(errorFilters({})).toEqual({ status: "open" });
    expect(errorFilters({ status: "all" })).toEqual({});
    expect(errorFilters({ status: "resolved", service: "worker", after: "abc" })).toEqual({ status: "resolved", service: "worker", cursor: "abc" });
    expect(errorFilters({ status: "gone", service: "mobile" })).toEqual({});
    expect(errorFilters({ status: ["ignored", "open"] })).toEqual({ status: "ignored" });
  });

  it("round-trips through the URL", () => {
    for (const f of [{ status: "open" as const }, {}, { status: "ignored" as const, service: "web" as const }, { service: "api" as const }]) {
      expect(errorFilters(Object.fromEntries(errorFilterParams(f)))).toEqual(f);
    }
    expect(errorFilterParams({ status: "open" }).toString()).toBe("");
    expect(errorFilterParams({}).toString()).toBe("status=all");
  });

  it("offers only the changes a status allows", () => {
    expect(errorChanges("open")).toEqual(["resolve", "ignore"]);
    expect(errorChanges("resolved")).toEqual(["reopen", "ignore"]);
    expect(errorChanges("ignored")).toEqual(["reopen"]);
  });

  it("says where an error happened", () => {
    expect(errorWhere({ route: "", job_kind: "export.write" })).toBe("export.write");
    expect(errorWhere({ route: "GET /v1/me", job_kind: "" })).toBe("GET /v1/me");
  });

  it("words every status, program and change in both languages", () => {
    for (const messages of [en, fr]) {
      const e = messages.App.admin.errors;
      for (const s of ERROR_STATUSES) expect(e.statuses[s], s).toBeTruthy();
      for (const s of ERROR_SERVICES) expect(e.services[s], s).toBeTruthy();
      for (const c of ["resolve", "ignore", "reopen"] as const) expect(e.change[c], c).toBeTruthy();
    }
  });

  it("matches the API's statuses and programs", () => {
    const sql = readFileSync(join(__dirname, "../../../../api/db/migrations/00092_error_tracking.sql"), "utf8");
    expect(sql).toContain(`status IN (${ERROR_STATUSES.map((s) => `'${s}'`).join(", ")})`);
    expect(sql).toContain(`service IN (${ERROR_SERVICES.map((s) => `'${s}'`).join(", ")})`);
  });
});
