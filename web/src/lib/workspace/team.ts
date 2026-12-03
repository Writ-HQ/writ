import { can, roles, type Role } from "./roles";

// The team rules the API enforces (decisions 0009 and 0010), for deciding
// what the Team page offers. The API checks every one again.

/** The roles `actor` may give someone: admins never make owners. */
export function assignableRoles(actor: Role): Role[] {
  if (!can(actor, "member.manage")) return [];
  return actor === "owner" ? [...roles] : roles.filter((r) => r !== "owner");
}

/** The roles `actor` may invite someone as: only owners invite owners. */
export const invitableRoles = assignableRoles;

/**
 * Whether `actor` may change or remove a member with role `target`. Not
 * themselves (they leave instead), and admins never act on owners.
 */
export function canManageMember(actor: Role, target: Role, self: boolean): boolean {
  if (self || !can(actor, "member.manage")) return false;
  return actor === "owner" || target !== "owner";
}

/** The link an invitee opens. The token rides in the fragment, which browsers never send to a server. */
export function inviteLink(origin: string, locale: string, token: string): string {
  return `${origin.replace(/\/+$/, "")}/${locale}/invite#${token}`;
}

/** An invitation token: 32 random bytes, base64url without padding. */
const TOKEN = /^[A-Za-z0-9_-]{43}$/;

/** The token in an invitation link's fragment, or null if there is none. */
export function tokenFromHash(hash: string): string | null {
  const token = hash.replace(/^#/, "").trim();
  return TOKEN.test(token) ? token : null;
}

export function isToken(value: unknown): value is string {
  return typeof value === "string" && TOKEN.test(value);
}
