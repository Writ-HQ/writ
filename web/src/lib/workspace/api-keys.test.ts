import { describe, expect, it } from "vitest";

import { expiresAt, isKeyRole, isLifetime, keyRoles } from "./api-keys";

describe("API keys", () => {
  it("offers roles up to the maker's own, never owner", () => {
    expect(keyRoles("owner")).toEqual(["admin", "staff", "volunteer"]);
    expect(keyRoles("admin")).toEqual(["admin", "staff", "volunteer"]);
    expect(keyRoles("staff")).toEqual(["staff", "volunteer"]);
    expect(keyRoles("volunteer")).toEqual(["volunteer"]);
    expect(isKeyRole("owner")).toBe(false);
    expect(isKeyRole("staff")).toBe(true);
  });

  it("works out the expiry", () => {
    const now = new Date("2026-12-10T12:00:00Z");
    expect(expiresAt(0, now)).toBeNull();
    expect(expiresAt(30, now)).toBe("2027-01-09T12:00:00.000Z");
    expect(isLifetime(365)).toBe(true);
    expect(isLifetime(1000)).toBe(false);
  });
});
