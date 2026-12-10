import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

import { describe, expect, it } from "vitest";

import en from "../../../messages/en.json";
import { actionKey, areas, entityHref, isArea, knownActions } from "./audit";

// Every Go file under api/internal that is not a test.
function goFiles(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return goFiles(path);
    return name.endsWith(".go") && !name.endsWith("_test.go") ? [path] : [];
  });
}

describe("the audit log's wording", () => {
  it("knows every action the API and the database record by name", () => {
    const recorded = new Set<string>();
    for (const file of goFiles(join(__dirname, "../../../../api/internal"))) {
      for (const m of readFileSync(file, "utf8").matchAll(/Action:\s*"([a-z_]+\.[a-z_]+)"/g)) recorded.add(m[1]!);
    }
    // And the actions database functions record themselves (an insert
    // into audit_log, its action the third value).
    const migrations = join(__dirname, "../../../../api/db/migrations");
    for (const name of readdirSync(migrations).filter((n) => n.endsWith(".sql"))) {
      const up = readFileSync(join(migrations, name), "utf8").split("-- +goose Down")[0]!;
      for (const m of up.matchAll(/INSERT INTO (?:public\.)?audit_log\s*\([^)]*\)\s*VALUES\s*\([^,]+,[^,]+,\s*'([a-z_]+\.[a-z_]+)'/g)) recorded.add(m[1]!);
    }
    expect(recorded).toContain("tenant.billing_changed");
    expect(recorded.size).toBeGreaterThan(30);
    const missing = [...recorded].filter((a) => !(knownActions as readonly string[]).includes(a));
    expect(missing).toEqual([]);
  });

  it("words every known action and area", () => {
    const actions = en.App.activity.actions as Record<string, string>;
    const named = en.App.activity.areas as Record<string, string>;
    for (const a of knownActions) expect(actions[actionKey(a)!], a).toBeTruthy();
    for (const a of areas) expect(named[a], a).toBeTruthy();
  });

  it("leaves unknown actions as they are", () => {
    expect(actionKey("person.deleted")).toBe("person__deleted");
    expect(actionKey("something.new")).toBeNull();
  });

  it("links people, cases and conversations only", () => {
    expect(entityHref("person", "p1")).toBe("/app/contacts/p1");
    expect(entityHref("case", "c1")).toBe("/app/casework/c1");
    expect(entityHref("social_thread", "t1")).toBe("/app/inbox/t1");
    expect(entityHref("export", "e1")).toBeNull();
    expect(entityHref("person", null)).toBeNull();
  });

  it("checks areas", () => {
    expect(isArea("person")).toBe(true);
    expect(isArea("person;")).toBe(false);
    expect(isArea(undefined)).toBe(false);
  });
});
