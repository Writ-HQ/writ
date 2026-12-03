import { describe, expect, it } from "vitest";

import { assignableRoles, canActOnInvitation, canManageMember, canResendInvitation, invitableRoles, inviteLink, isToken, tokenFromHash } from "./team";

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

describe("invitation actions", () => {
  const emailed = { delivery: "email", email_rejected_at: null } as const;

  it("offers Send again for emailed invitations the actor may issue", () => {
    expect(canResendInvitation("owner", { ...emailed, role: "owner" })).toBe(true);
    expect(canResendInvitation("owner", { ...emailed, role: "staff" })).toBe(true);
    expect(canResendInvitation("admin", { ...emailed, role: "volunteer" })).toBe(true);
  });

  it("hides Send again from admins on invitations to be an owner", () => {
    expect(canResendInvitation("admin", { ...emailed, role: "owner" })).toBe(false);
  });

  it("hides Send again when the provider refused the address", () => {
    expect(canResendInvitation("owner", { ...emailed, role: "staff", email_rejected_at: "2026-12-04T15:04:05Z" })).toBe(false);
  });

  it("hides Send again for links and for roles that cannot invite", () => {
    expect(canResendInvitation("owner", { role: "staff", delivery: "link", email_rejected_at: null })).toBe(false);
    expect(canResendInvitation("staff", { ...emailed, role: "volunteer" })).toBe(false);
    expect(canResendInvitation("volunteer", { ...emailed, role: "volunteer" })).toBe(false);
  });

  it("lets only owners revoke invitations to be an owner", () => {
    expect(canActOnInvitation("owner", { role: "owner" })).toBe(true);
    expect(canActOnInvitation("admin", { role: "owner" })).toBe(false);
    expect(canActOnInvitation("admin", { role: "admin" })).toBe(true);
    expect(canActOnInvitation("staff", { role: "volunteer" })).toBe(false);
  });
});
