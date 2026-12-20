import type { components } from "../api/schema.gen";

// What each role may do, for deciding what the web app shows. The API
// decides what is allowed (api/internal/tenants/permissions.go); this copy
// only hides what would be refused. roles.test.ts fails if the two differ.

export type Role = components["schemas"]["Role"];

export type Permission =
  | "tenant.read"
  | "tenant.update"
  | "member.read"
  | "member.manage"
  | "person.read"
  | "person.write"
  | "person.delete"
  | "activity.manage"
  | "tag.manage"
  | "field.manage"
  | "case.read"
  | "case.write"
  | "case.delete"
  | "topic.manage"
  | "list.read"
  | "list.manage"
  | "import.manage"
  | "export.manage"
  | "mailing.write"
  | "mailing.send"
  | "mail_settings.manage"
  | "form.read"
  | "form.manage"
  | "inbox.read"
  | "inbox.reply"
  | "social.manage"
  | "post.write"
  | "post.approve"
  | "payment.read"
  | "payment.request"
  | "payment.manage"
  | "api_key.manage"
  | "webhook.manage"
  | "mailbox.manage_own"
  | "membership.read"
  | "membership.write"
  | "membership.manage"
  | "shift.read"
  | "shift.write"
  | "shift.manage"
  | "petition.read"
  | "petition.write"
  | "petition.manage"
  | "event.read"
  | "event.write"
  | "event.manage"
  | "billing.manage"
  | "breach.report"
  | "breach.manage"
  | "map.read"
  | "assist.manage"
  | "audit.read";

const manager: readonly Permission[] = [
  "tenant.read",
  "tenant.update",
  "member.read",
  "member.manage",
  "person.read",
  "person.write",
  "person.delete",
  "activity.manage",
  "tag.manage",
  "field.manage",
  "case.read",
  "case.write",
  "case.delete",
  "topic.manage",
  "list.read",
  "list.manage",
  "import.manage",
  "export.manage",
  "mailing.write",
  "mailing.send",
  "mail_settings.manage",
  "form.read",
  "form.manage",
  "inbox.read",
  "inbox.reply",
  "social.manage",
  "post.write",
  "post.approve",
  "payment.read",
  "payment.request",
  "api_key.manage",
  "webhook.manage",
  "mailbox.manage_own",
  "membership.read",
  "membership.write",
  "membership.manage",
  "shift.read",
  "shift.write",
  "shift.manage",
  "petition.read",
  "petition.write",
  "petition.manage",
  "breach.report",
  "event.read",
  "event.write",
  "event.manage",
  "map.read",
  "assist.manage",
];

export const rolePermissions: Record<Role, readonly Permission[]> = {
  owner: [...manager, "payment.manage", "billing.manage", "breach.manage", "audit.read"],
  admin: manager,
  staff: [
    "tenant.read",
    "member.read",
    "person.read",
    "person.write",
    "person.delete",
    "case.read",
    "case.write",
    "list.read",
    "list.manage",
    "mailing.write",
    "form.read",
    "inbox.read",
    "inbox.reply",
    "post.write",
    "payment.read",
    "payment.request",
    "membership.read",
    "membership.write",
    "shift.read",
    "shift.write",
    "petition.read",
    "petition.write",
    "breach.report",
    "event.read",
    "event.write",
    "map.read",
    "mailbox.manage_own",
  ],
  volunteer: ["tenant.read", "list.read", "breach.report"],
};

/** Whether a role may do something. Anything else is refused by the API. */
export function can(role: Role, permission: Permission): boolean {
  return rolePermissions[role].includes(permission);
}

/** Roles from most to least access, for lists and pickers. */
export const roles: readonly Role[] = ["owner", "admin", "staff", "volunteer"];
