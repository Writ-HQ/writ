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

/** What the Team page knows of an open invitation, for deciding what it offers. */
export type InvitationState = { role: Role; delivery: "email" | "link"; email_rejected_at: string | null };

/**
 * Whether `actor` may revoke an invitation, or replace it by inviting the
 * address again: the same rule as inviting (only owners for owners).
 */
export function canActOnInvitation(actor: Role, invitation: Pick<InvitationState, "role">): boolean {
  return invitableRoles(actor).includes(invitation.role);
}

/**
 * Whether the Team page offers "Send again": for an emailed invitation the
 * actor may issue, unless the mail provider refused the address for good
 * (it would refuse again; a link is the way then).
 */
export function canResendInvitation(actor: Role, invitation: InvitationState): boolean {
  return invitation.delivery === "email" && invitation.email_rejected_at === null && canActOnInvitation(actor, invitation);
}
