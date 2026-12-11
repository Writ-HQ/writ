import { can, type Permission, type Role } from "../../lib/workspace/roles";

// The security page's table of who may do what. Each row is a few of the
// app's own permissions, so the table cannot say something else than the
// app does (roles.ts, which a test pins to the API's).

export const ROLES = ["owner", "admin", "staff", "volunteer"] as const satisfies readonly Role[];

export const ACCESS = [
  { key: "lists", permissions: ["list.read"] },
  { key: "people", permissions: ["person.read", "person.write", "case.read", "case.write"] },
  { key: "write", permissions: ["mailing.write", "post.write", "inbox.reply"] },
  { key: "send", permissions: ["mailing.send", "post.approve"] },
  { key: "export", permissions: ["import.manage", "export.manage"] },
  { key: "team", permissions: ["member.manage"] },
  { key: "log", permissions: ["audit.read", "billing.manage"] },
] as const satisfies readonly { key: string; permissions: readonly Permission[] }[];

/** Whether a role may do everything in a row. */
export function allowed(role: Role, permissions: readonly Permission[]): boolean {
  return permissions.every((p) => can(role, p));
}
