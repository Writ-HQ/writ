import { describe, expect, it } from "vitest";

import { assignableRoles, canManageMember, invitableRoles, inviteLink, isToken, tokenFromHash } from "./team";

const token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde";

describe("team rules", () => {
  it("lets owners give any role and admins any but owner", () => {
    expect(assignableRoles("owner")).toEqual(["owner", "admin", "staff", "volunteer"]);
    expect(assignableRoles("admin")).toEqual(["admin", "staff", "volunteer"]);
    expect(assignableRoles("staff")).toEqual([]);
    expect(assignableRoles("volunteer")).toEqual([]);
  });

  it("lets only owners invite owners", () => {
    expect(invitableRoles("owner")).toContain("owner");
    expect(invitableRoles("admin")).not.toContain("owner");
  });

  it("keeps admins' hands off owners, and everyone's off themselves", () => {
    expect(canManageMember("owner", "owner", false)).toBe(true);
    expect(canManageMember("admin", "owner", false)).toBe(false);
    expect(canManageMember("admin", "staff", false)).toBe(true);
    expect(canManageMember("owner", "owner", true)).toBe(false);
    expect(canManageMember("staff", "volunteer", false)).toBe(false);
  });
});

describe("invitation links", () => {
  it("puts the token in the fragment", () => {
    expect(inviteLink("https://app.example.test/", "fr", token)).toBe(`https://app.example.test/fr/invite#${token}`);
  });

  it("reads the token back from the fragment", () => {
    expect(tokenFromHash(`#${token}`)).toBe(token);
    expect(isToken(token)).toBe(true);
  });

  it("ignores a fragment that is not a token", () => {
    expect(tokenFromHash("")).toBeNull();
    expect(tokenFromHash("#short")).toBeNull();
    expect(tokenFromHash(`#${token}x`)).toBeNull();
    expect(tokenFromHash("#<script>alert(1)</script>aaaaaaaaaaaaaaaaaaaaaaaa")).toBeNull();
  });
});
