import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import { can, rolePermissions, roles, type Role } from "./roles";

// The web app's copy of the permission table must be the API's. This reads
// the Go source, so changing one without the other fails here.
const goSource = readFileSync(fileURLToPath(new URL("../../../../api/internal/tenants/permissions.go", import.meta.url)), "utf8");

function goTable(): Record<string, string[]> {
  const names = new Map<string, string>();
  for (const m of goSource.matchAll(/(\w+)\s+Permission\s*=\s*"([^"]+)"/g)) names.set(m[1]!, m[2]!);
  const block = goSource.slice(goSource.indexOf("var rolePermissions"));
  const table: Record<string, string[]> = {};
  for (const m of block.matchAll(/Role(\w+):\s*\{([^}]*)\}/g)) {
    const role = m[1]!.toLowerCase();
    table[role] = m[2]!
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean)
      .map((name) => {
        const value = names.get(name);
        if (!value) throw new Error(`unknown permission ${name} in permissions.go`);
        return value;
      });
  }
  return table;
}

describe("roles", () => {
  it("match the API's permission table", () => {
    const table = goTable();
    expect(Object.keys(table).sort()).toEqual([...roles].sort());
    for (const role of roles) {
      expect([...rolePermissions[role]].sort(), role).toEqual([...table[role]!].sort());
    }
  });

  it.each<[Role, boolean]>([
    ["owner", true],
    ["admin", true],
    ["staff", false],
    ["volunteer", false],
  ])("only owners and admins export: %s", (role, allowed) => {
    expect(can(role, "export.manage")).toBe(allowed);
  });

  it("gives volunteers their lists, and a way to report a breach, and nothing else", () => {
    expect(rolePermissions.volunteer).toEqual(["tenant.read", "list.read", "breach.report"]);
    expect(can("volunteer", "person.read")).toBe(false);
  });

  it("lets everyone report a breach and only owners work one", () => {
    for (const role of roles) {
      expect(can(role, "breach.report")).toBe(true);
      expect(can(role, "breach.manage")).toBe(role === "owner");
    }
  });
});
