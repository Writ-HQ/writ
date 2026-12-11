import { describe, expect, it } from "vitest";

import { can } from "../../lib/workspace/roles";
import { ACCESS, allowed, ROLES } from "./access";

describe("the security page's table", () => {
  it("has no half-true row: a role may do all of one or none of it", () => {
    for (const { key, permissions } of ACCESS) {
      for (const role of ROLES) {
        const some = permissions.some((p) => can(role, p));
        expect(allowed(role, permissions), `${role}: ${key}`).toBe(some);
      }
    }
  });

  it("lets only owners and admins export", () => {
    const { permissions } = ACCESS.find((r) => r.key === "export")!;
    expect(ROLES.filter((r) => allowed(r, permissions))).toEqual(["owner", "admin"]);
  });
});
